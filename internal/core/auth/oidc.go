package auth

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/limits"
	"example.com/myapp/internal/core/problem"
	"example.com/myapp/internal/core/secret"
	"example.com/myapp/internal/core/server"
	"example.com/myapp/internal/core/users"
	"example.com/myapp/internal/gen/api"
)

// sso talks to the OIDC provider. It connects at the first sign-in, so the
// app also starts when the provider is down.
type sso struct {
	config      Config
	redirectURL string
	client      *http.Client

	mu       sync.Mutex // of provider
	provider *oidc.Provider
}

func newSSO(app config.Config, config Config) *sso {
	return &sso{config: config, redirectURL: app.PublicURL + "/auth/callback", client: &http.Client{Timeout: 10 * time.Second}}
}

func (s *sso) connect(ctx context.Context) (*oidc.Provider, *oauth2.Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.provider == nil {
		// The provider keeps this context to fetch keys later, so it must outlive the request.
		provider, err := oidc.NewProvider(oidc.ClientContext(context.WithoutCancel(ctx), s.client), s.config.Issuer)
		if err != nil {
			return nil, nil, fmt.Errorf("connect to OIDC provider: %w", err)
		}
		s.provider = provider
	}
	return s.provider, &oauth2.Config{
		ClientID: s.config.ClientID, ClientSecret: s.config.ClientSecret,
		Endpoint: s.provider.Endpoint(), RedirectURL: s.redirectURL, Scopes: s.config.Scopes,
	}, nil
}

// Why somebody goes to the provider. Those who are signed in go there again to show who they are.
const (
	toSignIn = "sign-in"
	toProve  = "proof"
)

const startLifetime = 10 * time.Minute

// It only stops a flood, so an office never notices it.
var ssoRequests = limits.Limit{Name: "single sign-on", Max: 300, Per: time.Minute}

// Routes returns the handler for everything under /auth/. A provider sends the browser here, so
// these are not in the contract.
func (a *Auth) Routes() http.Handler {
	mux := http.NewServeMux()
	if a.config.SSO {
		mux.HandleFunc("GET /auth/login", a.limited(a.login))
		mux.HandleFunc("GET /auth/callback", a.limited(a.callback))
	}
	mux.HandleFunc("POST /auth/logout", a.logout)
	return mux
}

func (a *Auth) limited(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := limits.Count(r.Context(), a.database, ssoRequests.By(a.visitor(r).network)); err != nil {
			a.refuse(w, r, err)
			return
		}
		next(w, r)
	}
}

func (a *Auth) login(w http.ResponseWriter, r *http.Request) {
	cookie, address, err := a.start(r.Context(), toSignIn, safePath(r.URL.Query().Get("next")), nil)
	if err != nil {
		a.refuse(w, r, err)
		return
	}
	http.SetCookie(w, cookie)
	http.Redirect(w, r, address, http.StatusSeeOther)
}

var errUnreachable = problem.New(http.StatusBadGateway, "sso_unreachable", "The sign-in service cannot be reached. Try again in a minute.")

// start returns the address of the provider, and the cookie with which this browser can come back.
// Everything else stays in the database, so nobody can change what the start was for.
func (a *Auth) start(ctx context.Context, purpose, next string, session []byte) (*http.Cookie, string, error) {
	_, client, err := a.sso.connect(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", errUnreachable, err)
	}
	token, hash := secret.New()
	nonce, verifier := rand.Text(), oauth2.GenerateVerifier()
	options := []oauth2.AuthCodeOption{oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)}
	if purpose == toProve {
		// Somebody who finds a browser where the provider is still open must not get through.
		options = append(options, oauth2.SetAuthURLParam("prompt", "login"), oauth2.SetAuthURLParam("max_age", "0"))
	}
	err = db.DoInCore(ctx, a.database, func(tx db.Tx) error {
		q := queries.New(tx)
		if purpose == toProve {
			_, err := q.HoldSession(ctx, session)
			if err := db.FoundOr(err, "hold session", errSessionGone); err != nil {
				return err
			}
		}
		return q.CreateStart(ctx, queries.CreateStartParams{
			TokenHash: hash, Purpose: purpose, SessionHash: session, Nonce: nonce, Verifier: verifier, Next: next, ExpiresAt: db.Now().Add(startLifetime),
		})
	})
	if err != nil {
		return nil, "", fmt.Errorf("save start: %w", err)
	}
	return a.cookie("signin", token, startLifetime), client.AuthCodeURL(stateOf(hash), options...), nil
}

// stateOf returns what the provider sends back. It fits only the browser with the secret.
func stateOf(hash []byte) string { return base64.RawURLEncoding.EncodeToString(hash) }

// takeStart returns the start of this browser, once. It is also gone when the rest fails.
func (a *Auth) takeStart(r *http.Request) (queries.SignInStart, error) {
	cookie, err := r.Cookie(a.cookieName("signin"))
	if err != nil {
		return queries.SignInStart{}, errors.New("no sign-in cookie")
	}
	hash := secret.Hash(cookie.Value)
	started, err := db.InCore(r.Context(), a.database, func(tx db.Tx) (queries.SignInStart, error) {
		started, err := queries.New(tx).TakeStart(r.Context(), queries.TakeStartParams{TokenHash: hash, Now: db.Now()})
		return started, db.Found(err, "take start")
	})
	if err == nil && subtle.ConstantTimeCompare([]byte(stateOf(hash)), []byte(r.URL.Query().Get("state"))) != 1 {
		err = errors.New("state does not match")
	}
	return started, err
}

func (a *Auth) callback(w http.ResponseWriter, r *http.Request) {
	started, err := a.takeStart(r)
	http.SetCookie(w, a.cookie("signin", "", -1))
	if err != nil {
		a.fail(w, r, http.StatusBadRequest, "This sign-in has expired or was started in another browser.", err)
		return
	}
	if problem := r.URL.Query().Get("error"); problem != "" {
		a.fail(w, r, http.StatusForbidden, "The sign-in service refused the sign-in.", errors.New(problem))
		return
	}
	identity, provenAt, err := a.sso.finish(r.Context(), started, r.URL.Query().Get("code"))
	if err != nil {
		a.refuse(w, r, errors.Join(err, errNotVerified))
		return
	}
	if started.Purpose == toProve {
		err = a.proveAgain(r, started, identity, provenAt)
	} else {
		err = a.signIn(w, r, identity, provenAt)
	}
	if err != nil {
		a.refuse(w, r, err)
		return
	}
	http.Redirect(w, r, safePath(started.Next), http.StatusSeeOther)
}

func (a *Auth) signIn(w http.ResponseWriter, r *http.Request, identity users.Identity, provenAt time.Time) error {
	ctx := r.Context()
	cookie, err := db.InCore(ctx, a.database, func(tx db.Tx) (*http.Cookie, error) {
		userID, err := users.SaveSignIn(ctx, tx, identity, a.welcome)
		if err != nil {
			return nil, err
		}
		user, err := users.FindActor(ctx, tx, userID, a.ways())
		if err != nil {
			return nil, err
		}
		slog.InfoContext(ctx, "signed in", "user_id", userID, "admin", user.IsAdmin())
		return a.newSession(ctx, tx, a.visitor(r), userID, ssoSession, provenAt)
	})
	if err == nil {
		http.SetCookie(w, cookie)
	}
	return err
}

var (
	errOtherIdentity = problem.New(http.StatusForbidden, "other_identity", "At the sign-in service you are somebody else than here. Sign out there first, and try again.")
	errOtherSession  = problem.New(http.StatusForbidden, "other_session", "You are no longer signed in as the person who started this. Sign in, and try again.")
	errHasPassword   = problem.New(http.StatusConflict, "has_password", "This account signs in with a password.")
	errNotAsked      = problem.New(http.StatusForbidden, "not_asked", "The sign-in service did not ask who you are. Sign out there first, and try again.")
)

// proveAgain handles somebody who was signed in, and comes back from the provider. What the provider
// says now about their rights is saved, also when the proof itself is refused.
func (a *Auth) proveAgain(r *http.Request, started queries.SignInStart, identity users.Identity, provenAt time.Time) error {
	ctx, session := r.Context(), a.visitor(r).session
	refused, err := db.InCore(ctx, a.database, func(tx db.Tx) (refused, err error) {
		userID, err := users.UpdateIdentity(ctx, tx, identity)
		if errors.Is(err, db.ErrNotFound) {
			return errOtherIdentity, nil
		} else if err != nil {
			return nil, err
		}
		current, err := findSession(ctx, tx, session)
		switch {
		case errors.Is(err, db.ErrNotFound):
			return errOtherSession, nil
		case err != nil:
			return nil, err
		case !bytes.Equal(current.TokenHash, started.SessionHash):
			return errOtherSession, nil
		case current.UserID != userID:
			return errOtherIdentity, nil
		case db.Now().After(provenAt.Add(provenLifetime)):
			return errNotAsked, nil
		}
		return nil, prove(ctx, tx, userID, session, provenAt)
	})
	return errors.Join(refused, err)
}

func (a *Auth) AccountApiProveWithSso(ctx context.Context, _ api.AccountApiProveWithSsoRequestObject) (api.AccountApiProveWithSsoResponseObject, error) {
	err := db.DoInCore(ctx, a.database, func(tx db.Tx) error {
		if _, err := passwordOf(ctx, tx, users.Current(ctx).UserID); err == nil {
			return errHasPassword
		} else if !errors.Is(err, errNoPassword) {
			return err
		}
		return limits.CountIn(ctx, tx, ssoRequests.By(visitorOf(ctx).network))
	})
	if err != nil {
		return nil, err
	}
	cookie, address, err := a.start(ctx, toProve, "/account", secret.Hash(visitorOf(ctx).session))
	if errors.Is(err, errUnreachable) {
		slog.WarnContext(ctx, "sign-in service cannot be reached", "cause", err)
	}
	if err != nil {
		return nil, err
	}
	return api.AccountApiProveWithSso200JSONResponse{
		Body: api.GoToSignIn{Url: address}, Headers: api.AccountApiProveWithSso200ResponseHeaders{SetCookie: cookie.String()},
	}, nil
}

// Everybody can come back with a code that they made up, so that is no failure of the app.
var (
	errWrongCode   = problem.New(http.StatusBadRequest, "wrong_code", "The sign-in service does not know this sign-in.")
	errNotVerified = problem.New(http.StatusBadGateway, "not_verified", "The sign-in could not be verified.")
)

// finish exchanges the code and checks the ID token. It also returns when this person showed who
// they are. A provider can leave that out. Then this moment counts, but only when the app asked for
// a new sign-in: otherwise the provider can still have been open for somebody else.
func (s *sso) finish(ctx context.Context, started queries.SignInStart, code string) (users.Identity, time.Time, error) {
	claims, identity, err := s.identity(ctx, started, code)
	provenAt := db.Now()
	if seconds, told := claims["auth_time"].(float64); told {
		if earlier := time.Unix(int64(seconds), 0); earlier.Before(provenAt) {
			provenAt = earlier
		}
	} else if started.Purpose == toSignIn {
		provenAt = time.Unix(0, 0)
	}
	return identity, provenAt, err
}

func (s *sso) identity(ctx context.Context, started queries.SignInStart, code string) (map[string]any, users.Identity, error) {
	provider, client, err := s.connect(ctx)
	if err != nil {
		return nil, users.Identity{}, err
	}
	ctx = oidc.ClientContext(ctx, s.client)
	token, err := client.Exchange(ctx, code, oauth2.VerifierOption(started.Verifier))
	if err != nil {
		// The error of the library can contain the answer of the provider, which may hold secrets.
		var refused *oauth2.RetrieveError
		if errors.As(err, &refused) {
			err = fmt.Errorf("provider answered %q", refused.ErrorCode)
			if refused.ErrorCode == "invalid_grant" || refused.ErrorCode == "invalid_request" {
				err = fmt.Errorf("%w: %w", errWrongCode, err)
			}
		}
		return nil, users.Identity{}, fmt.Errorf("exchange code: %w", err)
	}
	rawIDToken, _ := token.Extra("id_token").(string)
	// Verify checks the signature, issuer, audience and expiry.
	idToken, err := provider.Verifier(&oidc.Config{ClientID: s.config.ClientID}).Verify(ctx, rawIDToken)
	if err != nil {
		return nil, users.Identity{}, fmt.Errorf("verify ID token: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(started.Nonce)) != 1 {
		return nil, users.Identity{}, fmt.Errorf("%w: nonce does not match", errWrongCode)
	}
	claims := map[string]any{}
	if err := idToken.Claims(&claims); err != nil {
		return nil, users.Identity{}, fmt.Errorf("read ID token: %w", err)
	}

	// Some providers put only part of the claims in the ID token.
	hasAddress, hasRights := claims["email"] != nil, s.config.AdminValue == "" || claims[s.config.AdminClaim] != nil
	info := map[string]any{}
	if !hasAddress || !hasRights || claims["email_verified"] == nil {
		info, err = s.userInfo(ctx, provider, token, idToken.Subject)
		switch {
		case err != nil && hasAddress && hasRights:
			// Signing in works without this answer. The address does not count as checked.
			slog.WarnContext(ctx, "sign-in service did not tell whether it checked the address", "request_id", server.RequestID(ctx), "cause", err)
			claims["email_verified"] = false
		case err != nil:
			return nil, users.Identity{}, err
		}
	}
	first, second := claims, info
	if !hasAddress {
		first, second = info, claims
	}
	email, _ := first["email"].(string)
	name, _ := cmp.Or(claims["name"], info["name"]).(string)
	if name == "" {
		name = email
	}
	return claims, users.Identity{
		Issuer: idToken.Issuer, Subject: idToken.Subject, Email: email, Name: name,
		EmailVerified: isVerified(email, first, second),
		IsAdmin:       s.config.AdminValue != "" && hasValue(cmp.Or(claims[s.config.AdminClaim], info[s.config.AdminClaim]), s.config.AdminValue),
	}, nil
}

// userInfo asks the provider for more claims. UserInfo of the library refuses the whole answer
// when it does not understand email_verified.
func (s *sso) userInfo(ctx context.Context, provider *oidc.Provider, token *oauth2.Token, subject string) (map[string]any, error) {
	if provider.UserInfoEndpoint() == "" {
		return nil, nil
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, provider.UserInfoEndpoint(), nil)
	if err != nil {
		return nil, fmt.Errorf("get user info: %w", err)
	}
	token.SetAuthHeader(r)
	answer, err := s.client.Do(r)
	if err != nil {
		return nil, fmt.Errorf("get user info: %w", err)
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get user info: provider answered with status %d", answer.StatusCode)
	}
	claims := map[string]any{}
	if err := json.NewDecoder(io.LimitReader(answer.Body, 1<<20)).Decode(&claims); err != nil {
		return nil, fmt.Errorf("read user info: %w", err)
	}
	if claims["sub"] != subject {
		return nil, errors.New("get user info: answer is about another user")
	}
	return claims, nil
}

// isVerified tells what the provider says about the address: true, false or nothing. Many
// providers of companies say nothing, because they gave out the address themselves. The first
// source that says something decides. It can only say yes about the address that it has itself.
func isVerified(email string, sources ...map[string]any) *bool {
	var verified *bool
	for _, source := range sources {
		said, present := source["email_verified"]
		if present {
			verified = new((said == true || said == "true") && isSameAddress(source["email"], email))
		}
		if said != nil {
			break
		}
	}
	return verified
}

func isSameAddress(claim any, email string) bool {
	text, _ := claim.(string)
	one, err := users.CleanEmail(text)
	other, otherErr := users.CleanEmail(email)
	return err == nil && otherErr == nil && one == other
}

// hasValue accepts a claim that is one text or a list of texts.
func hasValue(claim any, value string) bool {
	switch claim := claim.(type) {
	case string:
		return claim == value
	case []any:
		return slices.Contains(claim, any(value))
	}
	return false
}

// refuse shows a problem.Error to the person, and hides everything else.
func (a *Auth) refuse(w http.ResponseWriter, r *http.Request, err error) {
	refused := problem.New(http.StatusInternalServerError, "internal", "Signing in failed.")
	errors.As(err, &refused)
	a.fail(w, r, refused.Status, refused.Title, err)
}

// fail shows a short page. The cause goes only to the log.
func (a *Auth) fail(w http.ResponseWriter, r *http.Request, status int, message string, cause error) {
	slog.WarnContext(r.Context(), "sign-in problem", "request_id", server.RequestID(r.Context()), "status", status, "cause", cause)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	fmt.Fprintf(w, "<!doctype html><title>Sign-in</title><h1>Sign-in</h1><p>%s</p><p><a href=\"/\">Go to the app</a></p>", html.EscapeString(message))
}
