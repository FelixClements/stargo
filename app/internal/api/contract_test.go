package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"example.com/myapp/internal/api/gen"
	"example.com/myapp/internal/auth"
	"example.com/myapp/internal/jobs"
	"example.com/myapp/internal/platform"
	"example.com/myapp/internal/store"
	"example.com/myapp/internal/testdb"
)

// This file checks the rules that hold for every operation in the contract. New
// operations are included automatically.

type operation struct {
	id, method, path, access string
	hasBody                  bool
}

func operations(t *testing.T) []operation {
	t.Helper()
	contract, err := loadContract()
	if err != nil {
		t.Fatal(err)
	}
	var all []operation
	for path, item := range contract.Paths.Map() {
		for method, op := range item.Operations() {
			access, _ := op.Extensions["x-access"].(string)
			all = append(all, operation{op.OperationID, method, path, access, op.RequestBody != nil})
		}
	}
	if len(all) == 0 {
		t.Fatal("the contract has no operations")
	}
	return all
}

// browser sends requests as one user. Without a user, it is not signed in.
type browser struct {
	t       *testing.T
	handler http.Handler
	user    *store.Actor
}

type userKey struct{}

// identifyForTest replaces the session cookie.
func identifyForTest(r *http.Request) (context.Context, error) {
	if user, ok := r.Context().Value(userKey{}).(store.Actor); ok {
		return auth.WithActor(r.Context(), user), nil
	}
	return r.Context(), nil
}

// send returns the status and stores a JSON answer in result, unless result is nil.
func (b browser) send(method, path, body string, result any) int {
	b.t.Helper()
	r := httptest.NewRequestWithContext(b.t.Context(), method, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if b.user != nil {
		r = r.WithContext(context.WithValue(r.Context(), userKey{}, *b.user))
	}
	w := httptest.NewRecorder()
	b.handler.ServeHTTP(w, r)
	if w.Code >= 400 && w.Header().Get("Content-Type") != "application/problem+json" {
		b.t.Errorf("%s %s: error %d is not a Problem: %s", method, path, w.Code, w.Body)
	}
	if result != nil {
		if err := json.Unmarshal(w.Body.Bytes(), result); err != nil {
			b.t.Fatalf("%s %s: status %d, answer is not JSON: %s", method, path, w.Code, w.Body)
		}
	}
	return w.Code
}

// want fails the test when the status is not the expected one.
func (b browser) want(status int, method, path, body string, result any) {
	b.t.Helper()
	if got := b.send(method, path, body, result); got != status {
		b.t.Fatalf("%s %s: got status %d, want %d", method, path, got, status)
	}
}

// newApp returns browsers for two normal users and an administrator, with a real database.
func newApp(t *testing.T) (owner, stranger, admin browser) {
	t.Helper()
	db := testdb.New(t)
	queue, err := jobs.New(jobs.Deps{Store: db, Mail: platform.NewMailer(platform.MailConfig{}), PublicURL: "http://localhost"})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := NewHandler(&Server{Store: db, Jobs: queue}, identifyForTest)
	if err != nil {
		t.Fatal(err)
	}
	as := func(name string, isAdmin bool) browser {
		user := testdb.NewUser(t, db, name, isAdmin)
		return browser{t, handler, &user}
	}
	return as("owner", false), as("stranger", false), as("admin", true)
}

var pathParameter = regexp.MustCompile(`\{[^}]+\}`)

func TestAccessLevels(t *testing.T) {
	// The embedded interface is nil: reaching any handler panics, which fails the test.
	handler, err := NewHandler(struct{ gen.StrictServerInterface }{}, identifyForTest)
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range operations(t) {
		path := pathParameter.ReplaceAllString(op.path, uuid.NewString())
		t.Run(op.id, func(t *testing.T) {
			if op.access == "public" {
				t.Skip("public")
			}
			browser{t, handler, nil}.want(http.StatusUnauthorized, op.method, path, "", nil)
			if op.access == "admin" {
				user := store.Actor{UserID: uuid.New(), Email: "", Name: "", IsAdmin: false}
				browser{t, handler, &user}.want(http.StatusForbidden, op.method, path, "", nil)
			}
		})
	}
}

// ownership holds one test per operation with access level "user". The test must
// show that the stranger cannot reach what the owner created: status 404, or an
// empty list. Add entries in the test file of the feature.
var ownership = map[string]func(t *testing.T, owner, stranger browser){}

func TestEveryUserOperationHasOwnershipTest(t *testing.T) {
	known := map[string]bool{}
	for _, op := range operations(t) {
		known[op.id] = true
		reason, exempt := ownershipExemptions[op.id]
		_, tested := ownership[op.id]
		switch {
		case op.access != "user" && (tested || exempt):
			t.Errorf("%s: has access level %q, so it needs no ownership test or exemption", op.id, op.access)
		case op.access == "user" && !tested && !exempt:
			t.Errorf("%s: add ownership[%q] to the test file of this feature. It must prove that another user gets 404.", op.id, op.id)
		case tested && exempt:
			t.Errorf("%s: has an ownership test and an exemption; remove the exemption", op.id)
		case exempt && len(reason) < 20:
			t.Errorf("%s: explain the exemption", op.id)
		}
	}
	for id := range ownership {
		if !known[id] {
			t.Errorf("ownership test for unknown operation %s", id)
		}
	}
	for id := range ownershipExemptions {
		if !known[id] {
			t.Errorf("exemption for unknown operation %s", id)
		}
	}
}

func TestOwnership(t *testing.T) {
	for id, test := range ownership {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			owner, stranger, _ := newApp(t)
			test(t, owner, stranger)
		})
	}
}

func TestRequestRules(t *testing.T) {
	handler, err := NewHandler(struct{ gen.StrictServerInterface }{}, identifyForTest)
	if err != nil {
		t.Fatal(err)
	}
	user := browser{t, handler, &store.Actor{UserID: uuid.New(), Email: "", Name: "", IsAdmin: false}}
	user.want(http.StatusNotFound, "GET", "/api/v1/unknown", "", nil)
	user.user.IsAdmin = true
	for _, op := range operations(t) {
		if op.hasBody {
			path := pathParameter.ReplaceAllString(op.path, uuid.NewString())
			user.want(http.StatusRequestEntityTooLarge, op.method, path, `"`+strings.Repeat("x", maxBodyBytes)+`"`, nil)
		}
	}
}
