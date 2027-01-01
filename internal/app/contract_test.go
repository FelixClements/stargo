package app_test

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"

	"example.com/myapp/internal/apptest"
	"example.com/myapp/internal/core/contract"
	"example.com/myapp/internal/core/testdb"
	"example.com/myapp/internal/gen/api"
)

func TestMain(m *testing.M) { testdb.Main(m) }

// This file calls every operation of the contract as everybody who may not use it. A new
// operation is included by itself.

type operation struct {
	id, method, path, access string
	hasBody, hasQuery        bool // that it cannot do without
}

func operations(t *testing.T) []operation {
	t.Helper()
	document, _, err := contract.Load(func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	var all []operation
	for path, item := range document.Paths.Map() {
		for method, op := range item.Operations() {
			access, _ := op.Extensions["x-access"].(string)
			hasQuery := slices.ContainsFunc(op.Parameters, func(p *openapi3.ParameterRef) bool { return p.Value.In == "query" && p.Value.Required })
			all = append(all, operation{op.OperationID, method, path, access, op.RequestBody != nil, hasQuery})
		}
	}
	if len(all) == 0 {
		t.Fatal("the contract has no operations")
	}
	return all
}

// address fills in the team. Records that the address asks for do not exist.
func (op operation) address(team uuid.UUID) string {
	path := strings.ReplaceAll(op.path, "{teamId}", team.String())
	return regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(path, uuid.NewString())
}

// reached is the answer of handlers that only tell that somebody reached them.
const reached = http.StatusTeapot

// offersAll has every operation, also those that never exist together.
type offersAll struct{ contract.SignIn }

func (offersAll) Offers(string) bool { return true }

// onlyAccess returns the API with all its checks, but without the features.
func onlyAccess(t *testing.T, app apptest.App) http.Handler {
	t.Helper()
	// The embedded interface is nil, so each handler panics.
	checks, err := contract.NewHandler(struct{ api.StrictServerInterface }{}, app.Database, offersAll{app.SignIn})
	if err != nil {
		t.Fatal(err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recover() != nil {
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(reached)
			}
		}()
		checks.ServeHTTP(w, r)
	})
}

func TestAccess(t *testing.T) {
	app := apptest.New(t)
	handler := onlyAccess(t, app)
	people := map[string]apptest.Person{
		"visitor": app.Visitor, "stranger": app.Stranger, "administrator": app.Admin,
		"member": app.Member, "manager": app.Manager, "owner": app.Owner,
	}
	// What each person gets. Everybody who is not here may use the operation.
	refused := map[string]map[string]int{
		"public":  {},
		"user":    {"visitor": 401},
		"member":  {"visitor": 401, "stranger": 404, "administrator": 404},
		"manager": {"visitor": 401, "stranger": 404, "administrator": 404, "member": 403},
		"owner":   {"visitor": 401, "stranger": 404, "administrator": 404, "member": 403, "manager": 403},
		"admin":   {"visitor": 401, "stranger": 403, "member": 403, "manager": 403, "owner": 403},
	}
	for _, op := range operations(t) {
		for name, person := range people {
			t.Run(op.id+" as "+name, func(t *testing.T) {
				want, isRefused := refused[op.access][name]
				// Somebody who may not use an operation does not hear that the request is wrong.
				body := ""
				if op.hasBody {
					body = `{"made up":`
				}
				if !isRefused && (op.hasBody || op.hasQuery) {
					want = http.StatusBadRequest
				} else if !isRefused {
					want = reached
				}
				person.With(handler).Want(want, op.method, op.address(app.Owner.Team), body, nil)
			})
		}
	}
}

func TestRequestRules(t *testing.T) {
	app := apptest.New(t)
	app.Owner.Want(http.StatusNotFound, "GET", "/api/v1/unknown", "", nil)
	for _, address := range []string{uuid.NewString(), "me", "%20"} {
		for _, op := range operations(t) {
			if slices.Contains([]string{"member", "manager", "owner"}, op.access) {
				path := strings.ReplaceAll(op.path, "{teamId}", address)
				app.Owner.Want(http.StatusNotFound, op.method, strings.ReplaceAll(path, "{id}", uuid.NewString()), "", nil)
			}
		}
	}
	for _, op := range operations(t) {
		if op.hasBody {
			body := fmt.Sprintf("%q", strings.Repeat("x", contract.MaxBodyBytes))
			app.Owner.Want(http.StatusRequestEntityTooLarge, op.method, op.address(app.Owner.Team), body, nil)
		}
	}
}

// Postgres cannot store the character with number 0. The answer is that the text is wrong, but only
// to somebody who may use the operation.
func TestUnusableText(t *testing.T) {
	app := apptest.New(t)
	app.Owner.Want(http.StatusBadRequest, "GET", "/api/v1/me?unknown=%00", "", nil)
	const body = `{"name":"a\u0000b"}`
	app.Owner.Want(http.StatusBadRequest, "POST", "/api/v1/teams", body, nil)
	app.Owner.Want(http.StatusBadRequest, "PUT", "/api/v1/teams/"+app.Owner.Team.String(), body, nil)
	app.Member.Want(http.StatusForbidden, "PUT", "/api/v1/teams/"+app.Owner.Team.String(), body, nil)
	app.Visitor.Want(http.StatusUnauthorized, "POST", "/api/v1/teams", body, nil)
}

func TestMe(t *testing.T) {
	app := apptest.New(t)
	var me api.Me
	app.Manager.Want(http.StatusOK, "GET", "/api/v1/me", "", &me)
	want := api.MyTeam{Id: app.Manager.Team, Name: "owner", Role: "manager"}
	if me.Name != "manager" || me.IsAdmin || len(me.Teams) != 2 || me.Teams[0].Role != "owner" || me.Teams[1] != want {
		t.Errorf("got %+v, want the owner of one team and the manager of another", me)
	}
}
