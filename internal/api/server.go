// Package api answers the operations of the API contract in spec/.
//
// Each feature has one file with handlers. A handler returns a Go error; this
// file turns it into a Problem.
package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	validator "github.com/oapi-codegen/nethttp-middleware"

	"example.com/myapp/internal/api/gen"
	"example.com/myapp/internal/auth"
	"example.com/myapp/internal/jobs"
	"example.com/myapp/internal/platform"
	"example.com/myapp/internal/store"
	"example.com/myapp/spec"
)

const maxBodyBytes = 1 << 20

// Server implements gen.StrictServerInterface.
type Server struct {
	Store *store.Store
	Jobs  *jobs.Queue
}

var (
	errUnauthenticated = errors.New("not signed in")
	errForbidden       = errors.New("not allowed")
)

// NewHandler returns the handler for /api/. Each request passes these checks in
// order: signed in (401), allowed (403), valid (400), and then the handler.
func NewHandler(server gen.StrictServerInterface, identify func(*http.Request) (context.Context, error)) (http.Handler, error) {
	contract, err := loadContract()
	if err != nil {
		return nil, err
	}
	strict := gen.NewStrictHandlerWithOptions(server, nil, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  writeBadRequest,
		ResponseErrorHandlerFunc: writeError,
	})
	routes := gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{ErrorHandlerFunc: writeBadRequest})
	checked := validator.OapiRequestValidatorWithOptions(contract, &validator.Options{
		Options: openapi3filter.Options{AuthenticationFunc: checkAccess},
		ErrorHandlerWithOpts: func(_ context.Context, err error, w http.ResponseWriter, r *http.Request, opts validator.ErrorHandlerOpts) {
			writeRefused(w, r, err, opts.StatusCode)
		},
	})(routes)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, err := identify(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		checked.ServeHTTP(w, r.WithContext(ctx))
	}), nil
}

// loadContract reads the contract and turns each x-access level into a security
// requirement. The app does not start when an operation has no valid level.
func loadContract() (*openapi3.T, error) {
	contract, err := openapi3.NewLoader().LoadFromData(spec.OpenAPI)
	if err != nil {
		return nil, fmt.Errorf("read API contract: %w", err)
	}
	contract.Servers = nil
	contract.Components.SecuritySchemes = openapi3.SecuritySchemes{"session": &openapi3.SecuritySchemeRef{
		Value: &openapi3.SecurityScheme{Type: "apiKey", In: "cookie", Name: "session"},
	}}
	for path, item := range contract.Paths.Map() {
		for method, operation := range item.Operations() {
			switch level, _ := operation.Extensions["x-access"].(string); level {
			case "public":
				operation.Security = &openapi3.SecurityRequirements{}
			case "user", "admin":
				operation.Security = &openapi3.SecurityRequirements{{"session": []string{level}}}
			default:
				return nil, fmt.Errorf("%s %s has no valid access level", method, path)
			}
		}
	}
	return contract, nil
}

func checkAccess(ctx context.Context, input *openapi3filter.AuthenticationInput) error {
	actor, ok := auth.ActorFrom(input.RequestValidationInput.Request.Context())
	if !ok {
		return errUnauthenticated
	}
	for _, level := range input.Scopes {
		if level != "user" && !(level == "admin" && actor.IsAdmin()) {
			return errForbidden
		}
	}
	return nil
}

// actorOf returns the signed-in user in a handler. It must not be used in public operations.
func actorOf(ctx context.Context) store.Actor {
	actor, ok := auth.ActorFrom(ctx)
	if !ok {
		panic("actorOf used in a public operation")
	}
	return actor
}

// writeError turns the error of a handler into a Problem.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var conflict store.VersionConflictError
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeProblem(w, r, http.StatusNotFound, "not_found", "Not found", nil)
	case errors.Is(err, store.ErrNotAdmin):
		writeProblem(w, r, http.StatusForbidden, "not_allowed", "You are not allowed to do this", nil)
	case errors.Is(err, store.ErrBadCursor):
		writeProblem(w, r, http.StatusBadRequest, "invalid_request", "The request is not valid", ptr(err.Error()))
	case errors.As(err, &conflict):
		writeConflict(w, r, conflict)
	case r.Context().Err() != nil:
		// The client is gone, so nobody reads the answer.
		slog.InfoContext(r.Context(), "request cancelled", "request_id", platform.RequestID(r.Context()))
	default:
		slog.ErrorContext(r.Context(), "request failed", "request_id", platform.RequestID(r.Context()), "path", r.URL.Path, "error", err)
		writeProblem(w, r, http.StatusInternalServerError, "internal", "Something went wrong", nil)
	}
}

// writeRefused answers a request that did not reach a handler.
func writeRefused(w http.ResponseWriter, r *http.Request, err error, status int) {
	var tooLarge *http.MaxBytesError
	var invalid *openapi3.SchemaError
	switch {
	case errors.Is(err, errUnauthenticated):
		writeProblem(w, r, http.StatusUnauthorized, "not_signed_in", "Sign in first", nil)
	case errors.Is(err, errForbidden):
		writeProblem(w, r, http.StatusForbidden, "not_allowed", "You are not allowed to do this", nil)
	case errors.As(err, &tooLarge):
		writeProblem(w, r, http.StatusRequestEntityTooLarge, "too_large", "The request is too large", nil)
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
	slog.InfoContext(r.Context(), "bad request", "request_id", platform.RequestID(r.Context()), "error", err)
	writeProblem(w, r, http.StatusBadRequest, "invalid_request", "The request is not valid", nil)
}
