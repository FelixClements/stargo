// Package auth signs people in and finds out who sends a request.
package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"example.com/myapp/internal/platform"
	"example.com/myapp/internal/store"
)

// Auth handles the routes under /auth/ and the sessions.
type Auth struct {
	config Config
	app    platform.Config
	store  *store.Store
	signIn signIn
}

func New(app platform.Config, config Config, s *store.Store) *Auth {
	return &Auth{config: config, app: app, store: s, signIn: newSignIn(app, config)}
}

type actorKey struct{}

// WithActor returns a context that belongs to a signed-in user.
func WithActor(ctx context.Context, actor store.Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, actor)
}

// ActorFrom returns the signed-in user, if there is one.
func ActorFrom(ctx context.Context) (store.Actor, bool) {
	actor, ok := ctx.Value(actorKey{}).(store.Actor)
	return actor, ok
}

// Identify finds the signed-in user of a request. It is the only place that
// does so: other ways to sign in, such as device tokens, belong here. It does
// not refuse anybody; the access rules in the API contract do that.
func (a *Auth) Identify(r *http.Request) (context.Context, error) {
	cookie, err := r.Cookie(a.cookieName("session"))
	if err != nil {
		return r.Context(), nil
	}
	actor, err := a.store.SessionUser(r.Context(), cookie.Value)
	if errors.Is(err, store.ErrNotFound) {
		return r.Context(), nil
	}
	if err != nil {
		return nil, err
	}
	return WithActor(r.Context(), actor), nil
}

// startSession signs the user in with a new session and ends the old one.
func (a *Auth) startSession(w http.ResponseWriter, r *http.Request, user store.Actor) error {
	if old, err := r.Cookie(a.cookieName("session")); err == nil {
		if err := a.store.DeleteSession(r.Context(), old.Value); err != nil {
			return fmt.Errorf("end previous session: %w", err)
		}
	}
	token, err := a.store.CreateSession(r.Context(), user.UserID, a.config.SessionLifetime)
	if err != nil {
		return err
	}
	a.setCookie(w, "session", token, a.config.SessionLifetime)
	return nil
}

func (a *Auth) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(a.cookieName("session")); err == nil {
		if err := a.store.DeleteSession(r.Context(), cookie.Value); err != nil {
			a.fail(w, r, http.StatusInternalServerError, "Signing out failed. Try again.", err)
			return
		}
	}
	a.setCookie(w, "session", "", -1)
	w.WriteHeader(http.StatusNoContent)
}

// cookieName adds the __Host- prefix on HTTPS. Browsers then refuse the cookie
// when another subdomain tries to set it.
func (a *Auth) cookieName(name string) string {
	if a.app.Secure() {
		return "__Host-" + name
	}
	return name
}

// setCookie deletes the cookie when lifetime is negative.
func (a *Auth) setCookie(w http.ResponseWriter, name, value string, lifetime time.Duration) {
	maxAge := int(lifetime.Seconds())
	if lifetime < 0 {
		maxAge = -1
	}
	http.SetCookie(w, &http.Cookie{
		Name: a.cookieName(name), Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: a.app.Secure(), SameSite: http.SameSiteLaxMode,
	})
}

// safePath returns next when it is a path inside this app, and "/" otherwise.
// Browsers read "//host" and "/\host" as another site.
func safePath(next string) string {
	parsed, err := url.Parse(next)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || !strings.HasPrefix(next, "/") ||
		strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n\t") || strings.HasPrefix(next, "/auth/") {
		return "/"
	}
	return next
}
