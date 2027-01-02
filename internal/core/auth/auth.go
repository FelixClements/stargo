// Package auth signs people in and finds out who sends a request.
package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/jobs"
	"example.com/myapp/internal/core/server"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/users"
)

// Auth handles the routes under /auth/, the operations of sign_in.tsp, and the sessions.
type Auth struct {
	config   Config
	app      config.Config
	welcome  teams.Welcome
	database *db.Database
	queue    *jobs.Queue
	sso      sso
}

func New(app config.Config, config Config, welcome teams.Welcome, database *db.Database, queue *jobs.Queue) *Auth {
	return &Auth{config: config, app: app, welcome: welcome, database: database, queue: queue, sso: newSSO(app, config)}
}

// Offers tells whether the app has this. The names are those of Needs in spec/lib/access.tsp.
func (a *Auth) Offers(what string) bool {
	switch what {
	case "email":
		return a.config.Email
	case "signUp":
		return a.config.Email && a.config.SignUp
	case "mail":
		return a.config.Mail
	case "sso":
		return a.config.SSO
	case "sharedTeam":
		return a.welcome.Shared()
	}
	return false
}

func (a *Auth) ways() users.Ways {
	ways := users.Ways{Password: a.config.Email, Issuer: "", AdminBySSO: false}
	if a.config.SSO {
		ways.Issuer, ways.AdminBySSO = a.config.Issuer, a.config.AdminValue != ""
	}
	return ways
}

// visitor is what signing in needs to know about a request.
type visitor struct {
	network string // for the limits
	site    string // for the limits about one account
	session string // of this browser, which a new sign-in replaces
	device  string // to recognise the session later
}

type visitorKey struct{}

func visitorOf(ctx context.Context) visitor {
	from, _ := ctx.Value(visitorKey{}).(visitor)
	return from
}

func (a *Auth) visitor(r *http.Request) visitor {
	session := ""
	if cookie, err := r.Cookie(a.cookieName("session")); err == nil {
		session = cookie.Value
	}
	ip := server.ClientIP(r, a.app.TrustedProxies)
	return visitor{network: server.Network(ip), site: server.Site(ip), session: session, device: deviceOf(r.UserAgent())}
}

// Identify finds the signed-in user of a request. It is the only place that
// does so: other ways to sign in, such as device tokens, belong here. It does
// not refuse anybody; the access rules in the API contract do that.
func (a *Auth) Identify(r *http.Request) (context.Context, error) {
	from := a.visitor(r)
	ctx := context.WithValue(r.Context(), visitorKey{}, from)
	if from.session == "" {
		return ctx, nil
	}
	actor, err := db.InCore(ctx, a.database, func(tx db.Tx) (users.Actor, error) { return a.sessionUser(ctx, tx, from.session) })
	if errors.Is(err, db.ErrNotFound) {
		return ctx, nil
	}
	if err != nil {
		return nil, err
	}
	return users.WithActor(ctx, actor), nil
}

// newSession starts a session in the transaction that decided that this person may come in. It
// ends the old session of this browser, and returns the cookie.
func (a *Auth) newSession(ctx context.Context, tx db.Tx, from visitor, userID uuid.UUID, lifetime time.Duration, provenAt time.Time) (*http.Cookie, error) {
	if from.session != "" {
		if err := deleteSession(ctx, tx, from.session); err != nil {
			return nil, fmt.Errorf("end old session: %w", err)
		}
	}
	token, err := CreateSession(ctx, tx, userID, lifetime, provenAt, from.device)
	return a.cookie("session", token, lifetime), err
}

func (a *Auth) logout(w http.ResponseWriter, r *http.Request) {
	_, err := db.InCore(r.Context(), a.database, func(tx db.Tx) (struct{}, error) {
		return struct{}{}, deleteSession(r.Context(), tx, a.visitor(r).session)
	})
	if err != nil {
		a.fail(w, r, http.StatusInternalServerError, "Signing out failed. Try again.", err)
		return
	}
	http.SetCookie(w, a.cookie("session", "", -1))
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

// cookie makes a cookie, or deletes it when lifetime is negative.
func (a *Auth) cookie(name, value string, lifetime time.Duration) *http.Cookie {
	maxAge := int(lifetime.Seconds())
	if lifetime < 0 {
		maxAge = -1
	}
	return &http.Cookie{
		Name: a.cookieName(name), Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: a.app.Secure(), SameSite: http.SameSiteLaxMode,
	}
}

// safePath returns next when it is a path inside this app, and "/" otherwise.
// Browsers read "//host" and "/\host" as another site. No page here has a longer address than this.
func safePath(next string) string {
	parsed, err := url.Parse(next)
	if err != nil || len(next) > 2048 || parsed.IsAbs() || parsed.Host != "" || !strings.HasPrefix(next, "/") ||
		strings.Contains(parsed.Path, "//") || strings.ContainsAny(next, "\\\r\n\t") || strings.HasPrefix(path.Clean(parsed.Path)+"/", "/auth/") {
		return "/"
	}
	return next
}
