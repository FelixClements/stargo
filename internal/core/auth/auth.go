// Package auth signs people in and finds out who sends a request.
package auth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/users"
)

// Auth handles the routes under /auth/ and the sessions.
type Auth struct {
	config   Config
	app      config.Config
	welcome  teams.Welcome
	database *db.Database
	signIn   signIn
}

func New(app config.Config, config Config, welcome teams.Welcome, database *db.Database) *Auth {
	return &Auth{config: config, app: app, welcome: welcome, database: database, signIn: newSignIn(app, config)}
}

// Identify finds the signed-in user of a request. It is the only place that
// does so: other ways to sign in, such as device tokens, belong here. It does
// not refuse anybody; the access rules in the API contract do that.
func (a *Auth) Identify(r *http.Request) (context.Context, error) {
	cookie, err := r.Cookie(a.cookieName("session"))
	if err != nil {
		return r.Context(), nil
	}
	actor, err := db.InCore(r.Context(), a.database, func(tx db.Tx) (users.Actor, error) {
		return sessionUser(r.Context(), tx, cookie.Value)
	})
	if errors.Is(err, db.ErrNotFound) {
		return r.Context(), nil
	}
	if err != nil {
		return nil, err
	}
	return users.WithActor(r.Context(), actor), nil
}

// startSession saves the user, starts a new session and ends the old one of this browser.
func (a *Auth) startSession(w http.ResponseWriter, r *http.Request, identity users.Identity) (users.Actor, error) {
	ctx := r.Context()
	var token string
	actor, err := db.InCore(ctx, a.database, func(tx db.Tx) (users.Actor, error) {
		actor, err := users.SaveSignIn(ctx, tx, identity, a.welcome)
		if err != nil {
			return users.Actor{}, err
		}
		if err := a.endSession(r, tx); err != nil {
			return users.Actor{}, err
		}
		token, err = CreateSession(ctx, tx, actor.UserID, a.config.SessionLifetime)
		return actor, err
	})
	if err != nil {
		return users.Actor{}, err
	}
	a.setCookie(w, "session", token, a.config.SessionLifetime)
	return actor, nil
}

func (a *Auth) endSession(r *http.Request, tx db.Tx) error {
	cookie, err := r.Cookie(a.cookieName("session"))
	if err != nil {
		return nil // this browser has no session
	}
	return deleteSession(r.Context(), tx, cookie.Value)
}

func (a *Auth) logout(w http.ResponseWriter, r *http.Request) {
	_, err := db.InCore(r.Context(), a.database, func(tx db.Tx) (struct{}, error) { return struct{}{}, a.endSession(r, tx) })
	if err != nil {
		a.fail(w, r, http.StatusInternalServerError, "Signing out failed. Try again.", err)
		return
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
