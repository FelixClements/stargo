// Package apptest runs the whole app for the tests of a feature: real sign-in sessions, a real
// database, and people with each role.
//
//	app := apptest.New(t)
//	app.Member.Want(http.StatusCreated, "POST", "items", `{"name":"Lamp"}`, &item)
//	app.Stranger.Want(http.StatusNotFound, "GET", "items/"+item.Id.String(), "", nil)
package apptest

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/app"
	"example.com/myapp/internal/core/alerts"
	"example.com/myapp/internal/core/auth"
	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/files"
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
	Queue    *jobs.Queue
	Mail     *Mailbox
	Files    string // the folder
}

// Person sends requests as one user.
type Person struct {
	UserID uuid.UUID
	Team   uuid.UUID // the team of the owner, also for a stranger

	t       *testing.T
	handler http.Handler
	session string
	address string
}

// Everything is an app with every way to sign in.
var Everything = auth.Config{
	SSO: true, Issuer: testdb.Issuer, AdminClaim: "groups", AdminValue: "admins",
	Email: true, SignUp: true, Mail: true,
}

func New(t *testing.T) App { return NewWith(t, Everything, teams.Welcome{}) }

func NewWith(t *testing.T, who auth.Config, welcome teams.Welcome) App {
	t.Helper()
	database, mailbox := testdb.New(t), newMailbox(t)
	settings := config.Config{PublicURL: "http://localhost", TimeZone: time.UTC}
	folder := t.TempDir()
	store, err := files.Open(files.Config{Folder: folder, PerTeam: 30 << 20}, database)
	if err != nil {
		t.Fatal(err)
	}
	alarm := alerts.New(alerts.Config{}, nil, settings.PublicURL)
	queue, err := jobs.New(jobs.Deps{Database: database, Mail: mail.New(mailbox.config, settings.PublicURL), Files: store, PublicURL: settings.PublicURL, Alerts: alarm})
	if err != nil {
		t.Fatal(err)
	}
	signIn := auth.New(settings, who, welcome, database, queue)
	handler, err := app.NewHandler(settings, database, signIn, welcome, queue, store, alarm)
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
			return auth.CreateSession(t.Context(), tx, user.UserID, time.Hour, time.Now(), "")
		})
		if err != nil {
			t.Fatal(err)
		}
		return Person{UserID: user.UserID, Team: team, t: t, handler: handler, session: session, address: ""}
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
		Visitor:   Person{UserID: uuid.Nil, Team: owner.Team, t: t, handler: handler, session: "", address: ""},
		Database:  database, SignIn: signIn, Queue: queue, Mail: mailbox, Files: folder,
	}
}

// StartJobs runs the jobs until the end of the test. Without it, they wait.
func (app App) StartJobs() {
	t := app.Owner.t
	t.Helper()
	if err := app.Queue.Start(context.WithoutCancel(t.Context())); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Queue.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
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

// Enter sends a request that starts a session, and returns the person who is signed in with it.
func (p Person) Enter(path, body string) Person {
	p.t.Helper()
	w := p.do("POST", path, body)
	cookies := w.Result().Cookies()
	if w.Code != http.StatusNoContent || len(cookies) != 1 || cookies[0].Name != "session" || !cookies[0].HttpOnly {
		p.t.Fatalf("POST %s: got status %d and cookies %v, want a session: %s", path, w.Code, cookies, w.Body)
	}
	p.session = cookies[0].Value
	var me struct{ ID uuid.UUID }
	p.Want(http.StatusOK, "GET", "/api/v1/me", "", &me)
	p.UserID = me.ID
	return p
}

// From returns the same person, on a computer with another address.
func (p Person) From(address string) Person {
	p.address = address
	return p
}

// Send returns the status and stores a JSON answer in result, unless result is nil. An address
// that does not start with / is one of the team: "items" is /api/v1/teams/<team>/items.
func (p Person) Send(method, path, body string, result any) int {
	p.t.Helper()
	return p.read(p.do(method, path, body), method, path, result)
}

// Upload sends a file, and returns the status and the answer as Send does.
func (p Person) Upload(path string, content io.Reader, result any) int {
	p.t.Helper()
	return p.read(p.send("POST", path, "application/octet-stream", content), "POST", path, result)
}

// Download returns the whole answer.
func (p Person) Download(path string) *httptest.ResponseRecorder {
	p.t.Helper()
	return p.do("GET", path, "")
}

func (p Person) read(w *httptest.ResponseRecorder, method, path string, result any) int {
	p.t.Helper()
	if result != nil {
		if err := json.Unmarshal(w.Body.Bytes(), result); err != nil {
			p.t.Fatalf("%s %s: status %d, answer is not JSON: %s", method, path, w.Code, w.Body)
		}
	}
	return w.Code
}

func (p Person) do(method, path, body string) *httptest.ResponseRecorder {
	p.t.Helper()
	kind := ""
	if body != "" {
		kind = "application/json"
	}
	return p.send(method, path, kind, strings.NewReader(body))
}

func (p Person) send(method, path, kind string, body io.Reader) *httptest.ResponseRecorder {
	p.t.Helper()
	if !strings.HasPrefix(path, "/") {
		path = "/api/v1/teams/" + p.Team.String() + "/" + path
	}
	r := httptest.NewRequestWithContext(p.t.Context(), method, path, body)
	if kind != "" {
		r.Header.Set("Content-Type", kind)
	}
	if p.session != "" {
		r.AddCookie(&http.Cookie{Name: "session", Value: p.session})
	}
	if p.address != "" {
		r.RemoteAddr = net.JoinHostPort(p.address, "1234")
	}
	w := httptest.NewRecorder()
	p.handler.ServeHTTP(w, r)
	if w.Code >= 400 && w.Header().Get("Content-Type") != "application/problem+json" {
		p.t.Errorf("%s %s: error %d is not a Problem: %s", method, path, w.Code, w.Body)
	}
	return w
}

// Want fails the test when the status is not the expected one.
func (p Person) Want(status int, method, path, body string, result any) {
	p.t.Helper()
	if got := p.Send(method, path, body, result); got != status {
		p.t.Fatalf("%s %s: got status %d, want %d", method, path, got, status)
	}
}

// Visit goes to an address outside the contract, as a browser with this session and these cookies.
func (p Person) Visit(method, path string, cookies ...*http.Cookie) *http.Response {
	r := httptest.NewRequestWithContext(p.t.Context(), method, path, nil)
	if p.session != "" {
		r.AddCookie(&http.Cookie{Name: "session", Value: p.session})
	}
	for _, cookie := range cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	p.handler.ServeHTTP(w, r)
	return w.Result()
}

// At returns the person who has the session of a cookie.
func (p Person) At(session *http.Cookie) Person {
	p.session = session.Value
	return p
}

// Start sends a request that leads to the sign-in service, and returns that address and the cookies.
func (p Person) Start(path string) (string, []*http.Cookie) {
	p.t.Helper()
	w := p.do("POST", path, "")
	var answer struct{ URL string }
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil || w.Code != http.StatusOK {
		p.t.Fatalf("POST %s: got status %d: %s", path, w.Code, w.Body)
	}
	return answer.URL, w.Result().Cookies()
}
