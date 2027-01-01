// Package contract holds every request to the API contract, before a handler of
// a feature gets it. A handler returns a Go error, and this package turns it into a Problem.
package contract

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/google/uuid"
	validator "github.com/oapi-codegen/nethttp-middleware"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/files"
	"example.com/myapp/internal/core/problem"
	"example.com/myapp/internal/core/server"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/users"
	"example.com/myapp/internal/gen/api"
	"example.com/myapp/spec"
)

// MaxBodyBytes is the largest request that the API accepts.
const MaxBodyBytes = 1 << 20

var (
	errUnauthenticated = problem.New(http.StatusUnauthorized, "not_signed_in", "Sign in first")
	errNotMember       = db.ErrNotFound // also when the team exists, because others may not know that
	errForbidden       = teams.ErrNotAllowed
)

// SignIn finds out who sends a request, and knows which ways to sign in the app offers.
type SignIn interface {
	Identify(r *http.Request) (context.Context, error)
	Offers(what string) bool
}

// NewHandler returns the handler for /api/. Each request passes these checks in
// order: signed in (401), member of the team (404), allowed (403), valid (400), and then the handler.
func NewHandler(handlers api.StrictServerInterface, database *db.Database, signIn SignIn) (http.Handler, error) {
	contract, uploads, err := Load(signIn.Offers)
	if err != nil {
		return nil, err
	}
	strict := api.NewStrictHandlerWithOptions(handlers, nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  writeBadRequest,
		ResponseErrorHandlerFunc: writeError,
	})
	routes := api.HandlerWithOptions(strict, api.StdHTTPServerOptions{
		ErrorHandlerFunc: writeBadRequest, Middlewares: []api.MiddlewareFunc{giveFile(uploads)},
	})
	checked := validator.OapiRequestValidatorWithOptions(contract, &validator.Options{
		Options: openapi3filter.Options{AuthenticationFunc: checkAccess(database)},
		ErrorHandlerWithOpts: func(_ context.Context, err error, w http.ResponseWriter, r *http.Request, opts validator.ErrorHandlerOpts) {
			writeRefused(w, r, err, opts.StatusCode)
		},
	})(refuseUnusableText(routes))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, err := signIn.Identify(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if r.Header.Get("Content-Type") == fileType {
			// The validator reads a whole request in memory, so it does not get a file.
			ctx = context.WithValue(ctx, fileKey{}, r.Body)
			r.Body = http.NoBody
		}
		r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
		checked.ServeHTTP(w, r.WithContext(teams.WithSeat(ctx)))
	}), nil
}

// fileType is the type of a request that is a file, whatever is in it.
const fileType = "application/octet-stream"

type fileKey struct{}

// giveFile gives the operations that accept a file its content, after all checks of the contract.
func giveFile(uploads map[string]bool) api.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if uploads[r.Pattern] {
				content, isFile := r.Context().Value(fileKey{}).(io.ReadCloser)
				if !isFile {
					writeProblem(w, r, http.StatusUnsupportedMediaType, "not_a_file", "Send the content of the file as "+fileType, nil)
					return
				}
				server.AllowTime(w)
				r.Body = http.MaxBytesReader(w, content, files.MaxBytes)
			}
			next.ServeHTTP(w, r)
		})
	}
}

// refuseUnusableText refuses text that Postgres cannot store: the character with number 0, and
// bytes that are no text. No field or handler has to think of it.
func refuseUnusableText(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		usable := isUsable(r.URL.Path)
		for name, texts := range r.URL.Query() {
			usable = usable && isUsable(name) && !slices.ContainsFunc(texts, func(text string) bool { return !isUsable(text) })
		}
		if usable && strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				writeBadRequest(w, r, err)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			usable = isUsableJSON(body)
		}
		if !usable {
			writeError(w, r, problem.Invalid("The text contains a sign that cannot be saved. Remove it, or type the text again."))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isUsable(text string) bool { return utf8.ValidString(text) && !strings.Contains(text, "\x00") }

// isUsableJSON looks at the names and the texts after decoding, because \u0000 is only then visible.
func isUsableJSON(body []byte) bool {
	// Bytes that are no text, or half a character such as \ud800: only the strict reader refuses these.
	value, twice := jsontext.Value(body), jsontext.AllowDuplicateNames(true)
	if !value.IsValid(twice) && value.IsValid(twice, jsontext.AllowInvalidUTF8(true)) {
		return false
	}
	for decoder := json.NewDecoder(bytes.NewReader(body)); ; {
		token, err := decoder.Token()
		if err != nil {
			return true // the end, or a mistake that the handler reports
		}
		if text, isText := token.(string); isText && !isUsable(text) {
			return false
		}
	}
}

// Load reads the contract and turns each x-access level into a security
// requirement. The app does not start when an operation has no valid level. An operation that
// needs something that the app does not offer is left out, so its address does not exist. It also
// returns the operations that accept a file, as "POST /api/v1/...".
func Load(offers func(what string) bool) (*openapi3.T, map[string]bool, error) {
	contract, err := openapi3.NewLoader().LoadFromData(spec.OpenAPI)
	if err != nil {
		return nil, nil, fmt.Errorf("read API contract: %w", err)
	}
	contract.Servers = nil
	contract.Components.SecuritySchemes = openapi3.SecuritySchemes{"session": &openapi3.SecuritySchemeRef{
		Value: &openapi3.SecurityScheme{Type: "apiKey", In: "cookie", Name: "session"},
	}}
	uploads := map[string]bool{}
	for path, item := range contract.Paths.Map() {
		for method, operation := range item.Operations() {
			if needed, _ := operation.Extensions["x-needs"].(string); needed != "" && !offers(needed) {
				item.SetOperation(method, nil)
				continue
			}
			switch level, _ := operation.Extensions["x-access"].(string); level {
			case "public":
				operation.Security = &openapi3.SecurityRequirements{}
			case "user", "member", "manager", "owner", "admin":
				operation.Security = &openapi3.SecurityRequirements{{"session": []string{level}}}
			default:
				return nil, nil, fmt.Errorf("%s %s has no valid access level", method, path)
			}
			if body := operation.RequestBody; body != nil && body.Value.Content.Get(fileType) != nil {
				uploads[method+" "+path] = true
				operation.RequestBody = nil
			}
		}
		if len(item.Operations()) == 0 {
			contract.Paths.Delete(path)
		}
	}
	return contract, uploads, nil
}

// checkAccess decides who may call an operation. It leaves the member of the team for the handler.
func checkAccess(database *db.Database) openapi3filter.AuthenticationFunc {
	return func(ctx context.Context, input *openapi3filter.AuthenticationInput) error {
		actor, ok := users.ActorFrom(ctx)
		if !ok {
			return errUnauthenticated
		}
		for _, level := range input.Scopes {
			switch level {
			case "user":
			case "admin":
				if !actor.IsAdmin() {
					return errForbidden
				}
			case "member", "manager", "owner":
				teamID, err := uuid.Parse(input.RequestValidationInput.PathParams["teamId"])
				if err != nil {
					return errNotMember
				}
				member, err := teams.Find(ctx, database, teamID, actor.UserID)
				if err != nil {
					return err
				}
				if !member.Role.AtLeast(teams.Role(level)) {
					return errForbidden
				}
				teams.Sit(ctx, member)
			default:
				return errForbidden
			}
		}
		return nil
	}
}

// writeError turns the error of a handler into a Problem.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var conflict db.VersionConflictError
	var refused problem.Error
	switch {
	case errors.As(err, &refused):
		if refused.Wait > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(refused.Wait.Seconds())+1))
		}
		writeProblem(w, r, refused.Status, refused.Code, refused.Title, nil)
	case errors.As(err, &conflict):
		writeConflict(w, r, conflict)
	case r.Context().Err() != nil:
		// The client is gone, so nobody reads the answer.
		slog.InfoContext(r.Context(), "request cancelled", "request_id", server.RequestID(r.Context()))
	default:
		slog.ErrorContext(r.Context(), "request failed", "request_id", server.RequestID(r.Context()), "path", r.URL.Path, "error", err)
		writeProblem(w, r, http.StatusInternalServerError, "internal", "Something went wrong", nil)
	}
}

// writeRefused answers a request that did not reach a handler.
func writeRefused(w http.ResponseWriter, r *http.Request, err error, status int) {
	var tooLarge *http.MaxBytesError
	var invalid *openapi3.SchemaError
	var access *openapi3filter.SecurityRequirementsError
	switch {
	case errors.As(err, &tooLarge):
		writeProblem(w, r, http.StatusRequestEntityTooLarge, "too_large", "The request is too large", nil)
	case errors.As(err, &access):
		writeError(w, r, err)
	case status == http.StatusNotFound:
		writeProblem(w, r, status, "not_found", "Not found", nil)
	case status == http.StatusMethodNotAllowed:
		writeProblem(w, r, status, "method_not_allowed", "Method not allowed", nil)
	case errors.As(err, &invalid):
		// Only the place and the rule: the full error repeats what the client sent.
		detail := invalid.Reason
		if path := invalid.JSONPointer(); len(path) > 0 {
			detail = fmt.Sprintf("%v: %s", path, invalid.Reason)
		}
		writeProblem(w, r, http.StatusBadRequest, "invalid_request", "The request is not valid", &detail)
	default:
		writeBadRequest(w, r, err)
	}
}

func writeBadRequest(w http.ResponseWriter, r *http.Request, err error) {
	slog.InfoContext(r.Context(), "bad request", "request_id", server.RequestID(r.Context()), "error", err)
	writeProblem(w, r, http.StatusBadRequest, "invalid_request", "The request is not valid", nil)
}
