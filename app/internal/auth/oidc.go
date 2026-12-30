package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"example.com/myapp/internal/platform"
	"example.com/myapp/internal/store"
)

// Config holds the settings for single sign-on.
type Config struct {
	Issuer, ClientID, ClientSecret string
	Scopes                         []string
	// Users whose claim AdminClaim contains AdminValue are administrators.
	AdminClaim, AdminValue string
	SessionLifetime        time.Duration
}

func LoadConfig(env *platform.Env) Config {
	config := Config{
		Issuer:       env.Required("OIDC_ISSUER"),
		ClientID:     env.Required("OIDC_CLIENT_ID"),
		ClientSecret: env.Required("OIDC_CLIENT_SECRET"),
		Scopes:       strings.Fields(env.Optional("OIDC_SCOPES", "openid profile email")),
		AdminClaim:   env.Optional("OIDC_ADMIN_CLAIM", "groups"),
		AdminValue:   env.Optional("OIDC_ADMIN_VALUE", ""),
	}
	lifetime, err := time.ParseDuration(env.Optional("SESSION_LIFETIME", "12h"))
	if err != nil || lifetime < time.Minute {
		env.Fail("SESSION_LIFETIME", "must be a duration of at least 1m, such as 12h")
	}
	config.SessionLifetime = lifetime
	return config
}

// signIn talks to the OIDC provider. It connects at the first sign-in, so the
// app also starts when the provider is down.
type signIn struct {
	config      Config
	redirectURL string
	client      *http.Client
	state       *signInState
}

type signInState struct {
	mu       sync.Mutex
	provider *oidc.Provider
}

func newSignIn(app platform.Config, config Config) signIn {
	return signIn{
		config: config, redirectURL: app.PublicURL + "/auth/callback",
		client: &http.Client{Timeout: 10 * time.Second}, state: &signInState{},
	}
}

func (s signIn) connect(ctx context.Context) (*oidc.Provider, *oauth2.Config, error) {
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

// Routes returns the handler for everything under /auth/.
func (a *Auth) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /auth/login", a.login)
	mux.HandleFunc("GET /auth/callback", a.callback)
	mux.HandleFunc("POST /auth/logout", a.logout)
	return platform.LimitPerIP(60, a.app.TrustedProxies, mux)
}

func (a *Auth) login(w http.ResponseWriter, r *http.Request) {
	_, client, err := a.signIn.connect(r.Context())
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
	a.setCookie(w, "signin", base64.RawURLEncoding.EncodeToString(encoded), attemptLifetime)
	http.Redirect(w, r, client.AuthCodeURL(started.State, oidc.Nonce(started.Nonce), oauth2.S256ChallengeOption(started.Verifier)), http.StatusSeeOther)
}

func (a *Auth) callback(w http.ResponseWriter, r *http.Request) {
	started, err := a.readAttempt(r)
	a.setCookie(w, "signin", "", -1)
	if err != nil {
		a.fail(w, r, http.StatusBadRequest, "This sign-in has expired or was started in another browser.", err)
		return
	}
	if problem := r.URL.Query().Get("error"); problem != "" {
		a.fail(w, r, http.StatusForbidden, "The sign-in service refused the sign-in.", errors.New(problem))
		return
	}
	identity, err := a.signIn.finish(r.Context(), started, r.URL.Query().Get("code"))
	if err != nil {
		a.fail(w, r, http.StatusBadGateway, "The sign-in could not be verified.", err)
		return
	}
	user, err := a.store.SaveSignIn(r.Context(), identity)
	if err == nil {
		err = a.startSession(w, r, user)
	}
	if err != nil {
		a.fail(w, r, http.StatusInternalServerError, "Signing in failed.", err)
		return
	}
	slog.InfoContext(r.Context(), "signed in", "user_id", user.UserID, "admin", user.IsAdmin())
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
	return started, nil
}

// finish exchanges the code and checks the ID token.
func (s signIn) finish(ctx context.Context, started attempt, code string) (store.Identity, error) {
	provider, client, err := s.connect(ctx)
	if err != nil {
		return store.Identity{}, err
	}
	ctx = oidc.ClientContext(ctx, s.client)
	token, err := client.Exchange(ctx, code, oauth2.VerifierOption(started.Verifier))
	if err != nil {
		// The error of the library can contain the answer of the provider, which may hold secrets.
		var refused *oauth2.RetrieveError
		if errors.As(err, &refused) {
			return store.Identity{}, fmt.Errorf("exchange code: provider answered %q", refused.ErrorCode)
		}
		return store.Identity{}, fmt.Errorf("exchange code: %w", err)
	}
	rawIDToken, _ := token.Extra("id_token").(string)
	// Verify checks the signature, issuer, audience and expiry.
	idToken, err := provider.Verifier(&oidc.Config{ClientID: s.config.ClientID}).Verify(ctx, rawIDToken)
	if err != nil {
		return store.Identity{}, fmt.Errorf("verify ID token: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(started.Nonce)) != 1 {
		return store.Identity{}, errors.New("verify ID token: nonce does not match")
	}
	claims := map[string]any{}
	if err := idToken.Claims(&claims); err != nil {
		return store.Identity{}, fmt.Errorf("read ID token: %w", err)
	}

	// Some providers put only part of the claims in the ID token.
	if claims["email"] == nil || s.config.AdminValue != "" && claims[s.config.AdminClaim] == nil {
		if err := addUserInfo(ctx, provider, token, idToken.Subject, claims); err != nil {
			return store.Identity{}, err
		}
	}
	email, _ := claims["email"].(string)
	name, _ := claims["name"].(string)
	if name == "" {
		name = email
	}
	return store.Identity{
		Issuer: idToken.Issuer, Subject: idToken.Subject, Email: email, Name: name,
		IsAdmin: s.config.AdminValue != "" && hasValue(claims[s.config.AdminClaim], s.config.AdminValue),
	}, nil
}

func addUserInfo(ctx context.Context, provider *oidc.Provider, token *oauth2.Token, subject string, claims map[string]any) error {
	if provider.UserInfoEndpoint() == "" {
		return nil
	}
	info, err := provider.UserInfo(ctx, oauth2.StaticTokenSource(token))
	if err != nil {
		return fmt.Errorf("get user info: %w", err)
	}
	if info.Subject != subject {
		return errors.New("get user info: answer is about another user")
	}
	extra := map[string]any{}
	if err := info.Claims(&extra); err != nil {
		return fmt.Errorf("read user info: %w", err)
	}
	for name, value := range extra {
		if claims[name] == nil {
			claims[name] = value
		}
	}
	return nil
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
	slog.WarnContext(r.Context(), "sign-in problem", "request_id", platform.RequestID(r.Context()), "status", status, "cause", cause)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	fmt.Fprintf(w, "<!doctype html><title>Sign-in</title><h1>Sign-in</h1><p>%s</p><p><a href=\"/auth/login\">Try again</a></p>", message)
}
