package auth

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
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
	"example.com/myapp/internal/core/limits"
	"example.com/myapp/internal/core/problem"
	"example.com/myapp/internal/core/server"
	"example.com/myapp/internal/core/users"
)

// sso talks to the OIDC provider. It connects at the first sign-in, so the
// app also starts when the provider is down.
type sso struct {
	config      Config
	redirectURL string
	client      *http.Client
	state       *ssoState
}

type ssoState struct {
	mu       sync.Mutex
	provider *oidc.Provider
}

func newSSO(app config.Config, config Config) sso {
	return sso{
		config: config, redirectURL: app.PublicURL + "/auth/callback",
		client: &http.Client{Timeout: 10 * time.Second}, state: &ssoState{},
	}
}

func (s sso) connect(ctx context.Context) (*oidc.Provider, *oauth2.Config, error) {
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	if s.state.provider == nil {
		// The provider keeps this context to fetch keys later, so it must outlive the request.
		provider, err := oidc.NewProvider(oidc.ClientContext(context.WithoutCancel(ctx), s.client), s.config.Issuer)
		if err != nil {
			return nil, nil, fmt.Errorf("connect to OIDC provider: %w", err)
		}
		s.state.provider = provider
	}
	return s.state.provider, &oauth2.Config{
		ClientID: s.config.ClientID, ClientSecret: s.config.ClientSecret,
		Endpoint: s.state.provider.Endpoint(), RedirectURL: s.redirectURL, Scopes: s.config.Scopes,
	}, nil
}

// attempt ties a sign-in to the browser that started it. It is kept in a cookie.
type attempt struct{ State, Nonce, Verifier, Next string }

const attemptLifetime = 10 * time.Minute

var ssoRequests = limits.Limit{Name: "single sign-on", Max: 60, Per: time.Minute}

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
		err := limits.Count(r.Context(), a.database, ssoRequests.By(a.visitor(r).network))
		var tooMany problem.Error
		switch {
		case errors.As(err, &tooMany):
			a.fail(w, r, tooMany.Status, tooMany.Title, err)
		case err != nil:
			a.fail(w, r, http.StatusInternalServerError, "Signing in failed.", err)
		default:
			next(w, r)
		}
	}
}

func (a *Auth) login(w http.ResponseWriter, r *http.Request) {
	_, client, err := a.sso.connect(r.Context())
	if err != nil {
		a.fail(w, r, http.StatusBadGateway, "The sign-in service cannot be reached. Try again in a minute.", err)
		return
	}
	started := attempt{State: rand.Text(), Nonce: rand.Text(), Verifier: oauth2.GenerateVerifier(), Next: safePath(r.URL.Query().Get("next"))}
	encoded, err := json.Marshal(started)
	if err != nil {
		a.fail(w, r, http.StatusInternalServerError, "Signing in failed.", err)
		return
	}
	http.SetCookie(w, a.cookie("signin", base64.RawURLEncoding.EncodeToString(encoded), attemptLifetime))
	http.Redirect(w, r, client.AuthCodeURL(started.State, oidc.Nonce(started.Nonce), oauth2.S256ChallengeOption(started.Verifier)), http.StatusSeeOther)
}

func (a *Auth) callback(w http.ResponseWriter, r *http.Request) {
	started, err := a.readAttempt(r)
	http.SetCookie(w, a.cookie("signin", "", -1))
	if err != nil {
		a.fail(w, r, http.StatusBadRequest, "This sign-in has expired or was started in another browser.", err)
		return
	}
	if problem := r.URL.Query().Get("error"); problem != "" {
		a.fail(w, r, http.StatusForbidden, "The sign-in service refused the sign-in.", errors.New(problem))
		return
	}
	identity, err := a.sso.finish(r.Context(), started, r.URL.Query().Get("code"))
	if err != nil {
		a.fail(w, r, http.StatusBadGateway, "The sign-in could not be verified.", err)
		return
	}
	cookie, err := db.InCore(r.Context(), a.database, func(tx db.Tx) (*http.Cookie, error) {
		user, err := users.SaveSignIn(r.Context(), tx, identity, a.welcome)
		if err != nil {
			return nil, err
		}
		slog.InfoContext(r.Context(), "signed in", "user_id", user.UserID, "admin", user.IsAdmin())
		return a.newSession(r.Context(), tx, a.visitor(r), user.UserID, a.config.SSOSession)
	})
	if err != nil {
		a.fail(w, r, http.StatusInternalServerError, "Signing in failed.", err)
		return
	}
	http.SetCookie(w, cookie)
	http.Redirect(w, r, safePath(started.Next), http.StatusSeeOther)
}

func (a *Auth) readAttempt(r *http.Request) (attempt, error) {
	cookie, err := r.Cookie(a.cookieName("signin"))
	if err != nil {
		return attempt{}, errors.New("no sign-in cookie")
	}
	encoded, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil {
		return attempt{}, errors.New("unreadable sign-in cookie")
	}
	var started attempt
	if err := json.Unmarshal(encoded, &started); err != nil {
		return attempt{}, errors.New("unreadable sign-in cookie")
	}
	if started.State == "" || subtle.ConstantTimeCompare([]byte(started.State), []byte(r.URL.Query().Get("state"))) != 1 {
		return attempt{}, errors.New("state does not match")
	}
	if started.Nonce == "" || started.Verifier == "" {
		return attempt{}, errors.New("incomplete sign-in cookie")
	}
	return started, nil
}

// finish exchanges the code and checks the ID token.
func (s sso) finish(ctx context.Context, started attempt, code string) (users.Identity, error) {
	provider, client, err := s.connect(ctx)
	if err != nil {
		return users.Identity{}, err
	}
	ctx = oidc.ClientContext(ctx, s.client)
	token, err := client.Exchange(ctx, code, oauth2.VerifierOption(started.Verifier))
	if err != nil {
		// The error of the library can contain the answer of the provider, which may hold secrets.
		var refused *oauth2.RetrieveError
		if errors.As(err, &refused) {
			return users.Identity{}, fmt.Errorf("exchange code: provider answered %q", refused.ErrorCode)
		}
		return users.Identity{}, fmt.Errorf("exchange code: %w", err)
	}
	rawIDToken, _ := token.Extra("id_token").(string)
	// Verify checks the signature, issuer, audience and expiry.
	idToken, err := provider.Verifier(&oidc.Config{ClientID: s.config.ClientID}).Verify(ctx, rawIDToken)
	if err != nil {
		return users.Identity{}, fmt.Errorf("verify ID token: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(started.Nonce)) != 1 {
		return users.Identity{}, errors.New("verify ID token: nonce does not match")
	}
	claims := map[string]any{}
	if err := idToken.Claims(&claims); err != nil {
		return users.Identity{}, fmt.Errorf("read ID token: %w", err)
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
			return users.Identity{}, err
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
	return users.Identity{
		Issuer: idToken.Issuer, Subject: idToken.Subject, Email: email, Name: name,
		EmailVerified: isVerified(email, first, second),
		IsAdmin:       s.config.AdminValue != "" && hasValue(cmp.Or(claims[s.config.AdminClaim], info[s.config.AdminClaim]), s.config.AdminValue),
	}, nil
}

// userInfo asks the provider for more claims. UserInfo of the library refuses the whole answer
// when it does not understand email_verified.
func (s sso) userInfo(ctx context.Context, provider *oidc.Provider, token *oauth2.Token, subject string) (map[string]any, error) {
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

// fail shows a short page. The cause goes only to the log.
func (a *Auth) fail(w http.ResponseWriter, r *http.Request, status int, message string, cause error) {
	slog.WarnContext(r.Context(), "sign-in problem", "request_id", server.RequestID(r.Context()), "status", status, "cause", cause)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	fmt.Fprintf(w, "<!doctype html><title>Sign-in</title><h1>Sign-in</h1><p>%s</p><p><a href=\"/sign-in\">Try again</a></p>", message)
}
