// Package apptest runs the whole app for the tests of a feature: real sign-in sessions, a real
// database, and people with each role.
//
//	app := apptest.New(t)
//	app.Member.Want(http.StatusCreated, "POST", "items", `{"name":"Lamp"}`, &item)
//	app.Stranger.Want(http.StatusNotFound, "GET", "items/"+item.Id.String(), "", nil)
package apptest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/app"
	"example.com/myapp/internal/core/auth"
	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/jobs"
	"example.com/myapp/internal/core/mail"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/testdb"
)

// App has one team with an owner, a manager and two members. The stranger owns another team, and
// the administrator of the app is in neither.
type App struct {
	Owner, Manager, Member, Colleague, Stranger, Admin Person
	Visitor                                            Person // not signed in

	Database *db.Database
	SignIn   *auth.Auth
}

// Person sends requests as one user.
type Person struct {
	UserID uuid.UUID
	Team   uuid.UUID // the team of the owner, also for a stranger

	t       *testing.T
	handler http.Handler
	session string
}

func New(t *testing.T) App {
	t.Helper()
	database := testdb.New(t)
	settings := config.Config{PublicURL: "http://localhost"}
	signIn := auth.New(settings, auth.Config{}, teams.Welcome{}, database)
	queue, err := jobs.New(jobs.Deps{Database: database, Mail: mail.New(mail.Config{}), PublicURL: settings.PublicURL})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := app.NewHandler(settings, database, signIn, queue)
	if err != nil {
		t.Fatal(err)
	}

	newPerson := func(name string, isAdmin bool, team uuid.UUID, role teams.Role) Person {
		user := testdb.NewUser(t, database, name, isAdmin)
		session, err := db.InCore(t.Context(), database, func(tx db.Tx) (string, error) {
			if role != "" {
				if err := teams.Add(t.Context(), tx, team, user.UserID, role); err != nil {
					return "", err
				}
			}
			return auth.CreateSession(t.Context(), tx, user.UserID, time.Hour)
		})
		if err != nil {
			t.Fatal(err)
		}
		return Person{UserID: user.UserID, Team: team, t: t, handler: handler, session: session}
	}
	owner := newPerson("owner", false, uuid.Nil, "")
	owner.Team = ownTeam(t, database, owner.UserID)
	return App{
		Owner:     owner,
		Manager:   newPerson("manager", false, owner.Team, teams.RoleManager),
		Member:    newPerson("member", false, owner.Team, teams.RoleMember),
		Colleague: newPerson("colleague", false, owner.Team, teams.RoleMember),
		Stranger:  newPerson("stranger", false, owner.Team, ""),
		Admin:     newPerson("admin", true, owner.Team, ""),
		Visitor:   Person{UserID: uuid.Nil, Team: owner.Team, t: t, handler: handler, session: ""},
		Database:  database, SignIn: signIn,
	}
}

func ownTeam(t *testing.T, database *db.Database, userID uuid.UUID) uuid.UUID {
	t.Helper()
	own, err := db.InCore(t.Context(), database, func(tx db.Tx) ([]teams.Membership, error) {
		return teams.OfUser(t.Context(), tx, userID)
	})
	if err != nil || len(own) != 1 {
		t.Fatalf("got teams %v and error %v, want one team", own, err)
	}
	return own[0].ID
}

// InOwnTeam returns the same person, but in the team that they own.
func (p Person) InOwnTeam(app App) Person {
	p.t.Helper()
	p.Team = ownTeam(p.t, app.Database, p.UserID)
	return p
}

// With returns the same person, for another handler.
func (p Person) With(handler http.Handler) Person {
	p.handler = handler
	return p
}

// Send returns the status and stores a JSON answer in result, unless result is nil. An address
// that does not start with / is one of the team: "items" is /api/v1/teams/<team>/items.
func (p Person) Send(method, path, body string, result any) int {
	p.t.Helper()
	if !strings.HasPrefix(path, "/") {
		path = "/api/v1/teams/" + p.Team.String() + "/" + path
	}
	r := httptest.NewRequestWithContext(p.t.Context(), method, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if p.session != "" {
		r.AddCookie(&http.Cookie{Name: "session", Value: p.session})
	}
	w := httptest.NewRecorder()
	p.handler.ServeHTTP(w, r)
	if w.Code >= 400 && w.Header().Get("Content-Type") != "application/problem+json" {
		p.t.Errorf("%s %s: error %d is not a Problem: %s", method, path, w.Code, w.Body)
	}
	if result != nil {
		if err := json.Unmarshal(w.Body.Bytes(), result); err != nil {
			p.t.Fatalf("%s %s: status %d, answer is not JSON: %s", method, path, w.Code, w.Body)
		}
	}
	return w.Code
}

// Want fails the test when the status is not the expected one.
func (p Person) Want(status int, method, path, body string, result any) {
	p.t.Helper()
	if got := p.Send(method, path, body, result); got != status {
		p.t.Fatalf("%s %s: got status %d, want %d", method, path, got, status)
	}
}
