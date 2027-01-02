package app_test

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/apptest"
	"example.com/myapp/internal/core/auth"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/testdb"
	"example.com/myapp/internal/core/testdb/provider"
	"example.com/myapp/internal/core/users"
	"example.com/myapp/internal/gen/api"
)

const (
	account     = "/api/v1/account"
	newPassword = "another long password"
)

func accountOf(person apptest.Person) api.Account {
	var found api.Account
	person.Want(http.StatusOK, "GET", account, "", &found)
	return found
}

// signedIn starts a session for somebody, as if they just signed in.
func signedIn(t *testing.T, app apptest.App, userID uuid.UUID) apptest.Person {
	t.Helper()
	token, err := db.InCore(t.Context(), app.Database, func(tx db.Tx) (string, error) {
		return auth.CreateSession(t.Context(), tx, userID, time.Hour, db.Now(), "")
	})
	if err != nil {
		t.Fatal(err)
	}
	person := app.Visitor.At(&http.Cookie{Value: token})
	person.UserID = userID
	return person
}

// forgetProof makes every session older than a recent sign-in.
func forgetProof(t *testing.T, app apptest.App) {
	t.Helper()
	change(t, app, "UPDATE sessions SET proven_at = now() - interval '10 minutes'")
}

func deletion(teams ...uuid.UUID) string {
	ids := make([]string, len(teams))
	for i, team := range teams {
		ids[i] = fmt.Sprintf("%q", team)
	}
	return `{"teams":[` + strings.Join(ids, ",") + `]}`
}

func TestAccountPage(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	nora := register(app, "nora@example.com")
	second := app.Visitor.Enter(signIn, body("email", "nora@example.com", "password", password))
	third := app.Visitor.Enter(signIn, body("email", "nora@example.com", "password", password))
	nora.Want(http.StatusNoContent, "PUT", account+"/name", body("name", " Nora  Jones "), nil)
	app.Stranger.Want(http.StatusConflict, "PUT", account+"/name", body("name", "Eve"), nil)

	found := accountOf(nora)
	if found.Name != "Nora Jones" || !found.HasPassword || !found.IsProven || len(found.Teams) != 1 || found.Teams[0].AfterDeletion != "goes" || len(found.Sessions) != 3 {
		t.Fatalf("got %+v", found)
	}
	for _, session := range accountOf(second).Sessions {
		app.Stranger.Want(http.StatusNotFound, "DELETE", account+"/sessions/"+session.Id.String(), "", nil)
		if session.IsCurrent {
			nora.Want(http.StatusNoContent, "DELETE", account+"/sessions/"+session.Id.String(), "", nil)
		}
	}
	second.Want(http.StatusUnauthorized, "GET", account, "", nil)
	nora.Want(http.StatusNoContent, "DELETE", account+"/sessions", "", nil)
	third.Want(http.StatusUnauthorized, "GET", account, "", nil)
	if left := accountOf(nora).Sessions; len(left) != 1 || !left[0].IsCurrent {
		t.Errorf("got sessions %+v, want only this one", left)
	}
}

// A stolen session that is open for some time cannot take the account over.
func TestRecentSignIn(t *testing.T) {
	app := apptest.NewWith(t, apptest.Everything, teams.Welcome{})
	app.StartJobs()
	nora := register(app, "nora@example.com")
	nora.Want(http.StatusNoContent, "POST", account+"/address", body("email", "new@example.com"), nil)
	token := app.Mail.Wait("new@example.com", 1).Token()
	forgetProof(t, app)
	stranger := "/api/v1/admin/users/" + app.Stranger.UserID.String()
	for _, step := range []struct {
		person             apptest.Person
		method, path, body string
	}{
		{nora, "PUT", account + "/password", body("password", newPassword)},
		{nora, "POST", account + "/address", body("email", "eve@example.com")}, {nora, "PUT", account + "/address", body("token", token)},
		{nora, "POST", account + "/deletion", deletion()},
		{app.Admin, "PUT", stranger + "/administrator", ""}, {app.Admin, "DELETE", stranger + "/administrator", ""},
		{app.Admin, "PUT", stranger + "/block", ""}, {app.Admin, "DELETE", stranger + "/block", ""}, {app.Admin, "DELETE", stranger + "/sessions", ""},
	} {
		var refused api.Problem
		if got := step.person.Send(step.method, step.path, step.body, &refused); got != http.StatusForbidden || refused.Code != "prove_first" {
			t.Errorf("%s %s: got status %d and code %q", step.method, step.path, got, refused.Code)
		}
	}
	nora.Want(http.StatusForbidden, "POST", account+"/proof/password", body("password", newPassword), nil)
	nora.Want(http.StatusNoContent, "POST", account+"/proof/password", body("password", password), nil)
	nora.Want(http.StatusNoContent, "PUT", account+"/address", body("token", token), nil)
	app.Stranger.Want(http.StatusConflict, "POST", account+"/proof/password", body("password", password), nil)

	// Guessing here counts for the same limits as signing in.
	got := together(12, func(int) int {
		return nora.Send("POST", account+"/proof/password", body("password", newPassword), nil)
	})
	if got[http.StatusForbidden] != 10 || got[http.StatusTooManyRequests] != 2 {
		t.Errorf("got answers %v, want 10 tries", got)
	}
}

func TestChangePassword(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	nora := register(app, "nora@example.com")
	other := app.Visitor.Enter(signIn, body("email", "nora@example.com", "password", password))
	app.Visitor.Want(http.StatusNoContent, "POST", forgotten, body("email", "nora@example.com"), nil)
	reset := app.Mail.Wait("nora@example.com", 2).Token()
	nora.Want(http.StatusNoContent, "POST", account+"/address", body("email", "eve@example.com"), nil)
	address := app.Mail.Wait("eve@example.com", 1).Token()

	nora.Want(http.StatusNoContent, "PUT", account+"/password", body("password", newPassword), nil)
	other.Want(http.StatusUnauthorized, "GET", account, "", nil)
	app.Visitor.Want(http.StatusForbidden, "POST", signIn, body("email", "nora@example.com", "password", password), nil)
	app.Visitor.Want(http.StatusNotFound, "POST", openLink, body("token", reset), nil)
	nora.Want(http.StatusNotFound, "PUT", account+"/address", body("token", address), nil)
	app.Visitor.Enter(signIn, body("email", "nora@example.com", "password", newPassword))
	if email := app.Mail.Wait("nora@example.com", 3); !strings.Contains(email.Body, "Was this not you?") {
		t.Errorf("got email %q, want one about the change", email.Body)
	}
	// With single sign-on, there is no password and no address to change here.
	app.Stranger.Want(http.StatusConflict, "PUT", account+"/password", body("password", newPassword), nil)
	app.Stranger.Want(http.StatusConflict, "POST", account+"/address", body("email", "eve@example.com"), nil)
}

func TestChangesAreLimited(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	nora := register(app, "nora@example.com")
	for what, send := range map[string]func(i int) int{
		"password": func(int) int { return nora.Send("PUT", account+"/password", body("password", newPassword), nil) },
		"address": func(i int) int {
			return nora.Send("POST", account+"/address", body("email", fmt.Sprintf("nora%d@example.com", i)), nil)
		},
	} {
		if got := together(8, send); got[http.StatusNoContent] != 5 || got[http.StatusTooManyRequests] != 3 {
			t.Errorf("%s: got answers %v, want 5 changes", what, got)
		}
	}
}

func TestNewAddress(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	nora, eve := register(app, "nora@example.com"), register(app, "eve@example.com")

	// An address that somebody has gets the same answer. Only its owner reads why it does not work.
	nora.Want(http.StatusNoContent, "POST", account+"/address", body("email", "Eve@example.com"), nil)
	if email := app.Mail.Wait("eve@example.com", 2); email.Token() != "" || !strings.Contains(email.Body, "already belongs") {
		t.Errorf("got email %q, want one without a secret", email.Body)
	}
	nora.Want(http.StatusBadRequest, "POST", account+"/address", body("email", "nora@example.com"), nil)

	// Still open for the old address: a reset, an invitation, and another change.
	app.Visitor.Want(http.StatusNoContent, "POST", forgotten, body("email", "nora@example.com"), nil)
	reset := app.Mail.Wait("nora@example.com", 2).Token()
	app.Owner.Want(http.StatusNoContent, "POST", "invitations", invite("nora@example.com", "member"), nil)
	invitation := app.Mail.Wait("nora@example.com", 3).Token()
	var tokens []string
	for _, email := range []string{"new@example.com", "newer@example.com"} {
		nora.Want(http.StatusNoContent, "POST", account+"/address", body("email", email), nil)
		tokens = append(tokens, app.Mail.Wait(email, 1).Token())
	}

	// The link of one person does nothing for another, who could otherwise lose or get an account.
	for _, path := range []string{"POST " + account + "/address/link", "PUT " + account + "/address"} {
		method, path, _ := strings.Cut(path, " ")
		eve.Want(http.StatusForbidden, method, path, body("token", tokens[0]), nil)
		app.Visitor.Want(http.StatusUnauthorized, method, path, body("token", tokens[0]), nil)
		nora.Want(http.StatusNotFound, method, path, body("token", reset), nil)
	}
	app.Visitor.Want(http.StatusNotFound, "POST", openLink, body("token", tokens[0]), nil)
	app.Visitor.Want(http.StatusNotFound, "POST", useNew, body("token", tokens[0], "name", "Eve", "password", password), nil)
	app.Visitor.Want(http.StatusNotFound, "POST", useReset, body("token", tokens[0], "password", password), nil)

	var link api.NewAddress
	nora.Want(http.StatusOK, "POST", account+"/address/link", body("token", tokens[0]), &link)
	if link.Email != "new@example.com" {
		t.Errorf("got %+v", link)
	}
	nora.Want(http.StatusNoContent, "PUT", account+"/address", body("token", tokens[0]), nil)
	if email := app.Mail.Wait("nora@example.com", 4); !strings.Contains(email.Body, nora.UserID.String()) {
		t.Errorf("got email %q, want one with the number of the account", email.Body)
	}
	if found := accountOf(nora); found.Email != "new@example.com" {
		t.Errorf("got address %s", found.Email)
	}
	nora.Want(http.StatusNotFound, "PUT", account+"/address", body("token", tokens[1]), nil)
	app.Visitor.Want(http.StatusNotFound, "POST", useReset, body("token", reset, "password", password), nil)
	app.Visitor.Want(http.StatusNotFound, "POST", "/api/v1/invitation", body("token", invitation), nil)
	app.Visitor.Want(http.StatusForbidden, "POST", signIn, body("email", "nora@example.com", "password", password), nil)
	again := app.Visitor.Enter(signIn, body("email", "new@example.com", "password", password))

	// A new password also stops a change that somebody else may have started.
	ask := func(email string) string {
		again.Want(http.StatusNoContent, "POST", account+"/address", body("email", email), nil)
		return app.Mail.Wait(email, 1).Token()
	}
	started := ask("started@example.com")
	app.Visitor.Want(http.StatusNoContent, "POST", forgotten, body("email", "new@example.com"), nil)
	again = app.Visitor.Enter(useReset, body("token", app.Mail.Wait("new@example.com", 2).Token(), "password", newPassword))
	again.Want(http.StatusNotFound, "PUT", account+"/address", body("token", started), nil)

	// Even with a link that works, an address never gets a second account.
	late := ask("late@example.com")
	change(t, app, "UPDATE passwords SET email = 'late@example.com' WHERE user_id = $1", eve.UserID)
	again.Want(http.StatusConflict, "PUT", account+"/address", body("token", late), nil)
}

// Three people get a link for the same address, and use it at the same moment.
func TestOneAccountPerAddress(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	one, two := register(app, "one@example.com"), register(app, "two@example.com")
	for i := range 3 {
		email := fmt.Sprintf("wanted%d@example.com", i)
		one.Want(http.StatusNoContent, "POST", account+"/address", body("email", email), nil)
		first := app.Mail.Wait(email, 1).Token()
		two.Want(http.StatusNoContent, "POST", account+"/address", body("email", email), nil)
		second := app.Mail.Wait(email, 2).Token()
		app.Visitor.Want(http.StatusNoContent, "POST", newAccount, body("email", email), nil)
		third := app.Mail.Wait(email, 3).Token()
		got := together(3, func(n int) int {
			switch n {
			case 0:
				return one.Send("PUT", account+"/address", body("token", first), nil)
			case 1:
				return two.Send("PUT", account+"/address", body("token", second), nil)
			}
			return app.Visitor.Send("POST", useNew, body("token", third, "name", "Three", "password", password), nil)
		})
		if got[http.StatusNoContent] != 1 || got[http.StatusNotFound]+got[http.StatusConflict] != 2 {
			t.Errorf("got answers %v, want one account with this address", got)
		}
	}

	// Somebody who makes an account with the address goes first. Whoever waits for them holds nothing
	// else yet, so two people never wait for each other.
	one.Want(http.StatusNoContent, "POST", account+"/address", body("email", "last@example.com"), nil)
	token := app.Mail.Wait("last@example.com", 1).Token()
	answer := make(chan int, 1)
	inCore(t, app, func(tx db.Tx) error {
		if err := users.Lock(t.Context(), tx, "last@example.com"); err != nil {
			return err
		}
		go func() { answer <- one.Send("PUT", account+"/address", body("token", token), nil) }()
		time.Sleep(300 * time.Millisecond)
		return users.HoldForChange(t.Context(), tx, one.UserID)
	})
	if got := <-answer; got != http.StatusNoContent {
		t.Errorf("got status %d", got)
	}
}

func TestDeleteAccount(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	nora := register(app, "nora@example.com")
	own := accountOf(nora).Teams[0].Id
	app.Owner.Want(http.StatusNoContent, "POST", "invitations", invite("nora@example.com", "owner"), nil)
	nora.Want(http.StatusOK, "POST", "/api/v1/invitation/accept", accept(app.Mail.Wait("nora@example.com", 2).Token()), nil)
	app.Owner.Want(http.StatusNoContent, "DELETE", member(app.Owner), "", nil)

	// Now Nora is the only owner of a team with others.
	var refused api.Problem
	if got := nora.Send("POST", account+"/deletion", deletion(own), &refused); got != http.StatusConflict || refused.Code != "last_owner" {
		t.Errorf("got status %d and %+v", got, refused)
	}
	nora.Want(http.StatusNoContent, "PUT", member(app.Manager), role("owner"), nil)
	if got := nora.Send("POST", account+"/deletion", deletion(), &refused); got != http.StatusConflict || refused.Code != "teams_changed" {
		t.Errorf("a team would go without a warning: got status %d and %+v", got, refused)
	}
	if count := change(t, app, "UPDATE teams SET name = name WHERE id = $1", own); count != 1 {
		t.Error("the team is gone after a deletion that was refused")
	}
	nora.Want(http.StatusNoContent, "POST", account+"/deletion", deletion(own), nil)
	nora.Want(http.StatusUnauthorized, "GET", account, "", nil)
	if count := change(t, app, "UPDATE teams SET name = name WHERE id = $1", own); count != 0 {
		t.Error("the team that nobody can reach is still there")
	}
	if _, there := people(t, app.Manager)["Nora"]; there {
		t.Error("Nora is still in the other team")
	}
	app.Mail.Wait("nora@example.com", 3)
	app.Visitor.Want(http.StatusForbidden, "POST", signIn, body("email", "nora@example.com", "password", password), nil)
}

// While one person deletes their account, the other one leaves the team or does the same. A team
// never stays without an owner, and never goes without a warning.
func TestDeletingAtTheSameMoment(t *testing.T) {
	app := apptest.New(t)
	for i := range 8 {
		first := signedIn(t, app, testdb.NewUser(t, app.Database, fmt.Sprintf("a%d", i), false).UserID)
		second := signedIn(t, app, testdb.NewUser(t, app.Database, fmt.Sprintf("b%d", i), false).UserID)
		team, other := accountOf(first).Teams[0].Id, accountOf(second).Teams[0].Id
		change(t, app, "INSERT INTO team_members VALUES ($1, $2, 'owner', now()), ($3, $4, 'owner', now())", team, second.UserID, other, first.UserID)
		second.Team = team
		got := together(2, func(n int) int {
			if n == 0 {
				return first.Send("POST", account+"/deletion", deletion(), nil)
			}
			if i%2 == 0 {
				return second.Send("DELETE", member(second), "", nil)
			}
			return second.Send("POST", account+"/deletion", deletion(), nil)
		})
		if got[http.StatusNoContent] != 1 || got[http.StatusConflict] != 1 {
			t.Errorf("round %d: got answers %v, want that one waits for the other and is refused", i, got)
		}
		if count := change(t, app, "UPDATE teams SET name = name WHERE id IN ($1, $2)", team, other); count != 2 {
			t.Errorf("round %d: %d of 2 teams are left", i, count)
		}
	}
	orphans := change(t, app, "UPDATE teams SET name = name WHERE NOT EXISTS (SELECT FROM team_members WHERE team_id = teams.id AND role = 'owner')")
	if orphans != 0 {
		t.Errorf("%d teams have no owner", orphans)
	}
}

// ssoApp is an app with a sign-in service that works.
func ssoApp(t *testing.T, welcome teams.Welcome) (apptest.App, *provider.Provider) {
	t.Helper()
	service := provider.New(t)
	config := apptest.Everything
	config.Issuer, config.ClientID, config.ClientSecret, config.Scopes = service.URL, "app", "secret", []string{"openid"}
	app := apptest.NewWith(t, config, welcome)
	change(t, app, "UPDATE identities SET issuer = $1", service.URL)
	return app, service
}

// back returns from the sign-in service as this subject, to the app that sent somebody there.
func back(t *testing.T, service *provider.Provider, person apptest.Person, address, subject string, cookies []*http.Cookie) *http.Response {
	t.Helper()
	return backAs(t, service, person, address, subject, subject+"@work.example", cookies)
}

func backAs(t *testing.T, service *provider.Provider, person apptest.Person, address, subject, email string, cookies []*http.Cookie) *http.Response {
	t.Helper()
	location, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	service.IDToken["nonce"], service.IDToken["sub"], service.IDToken["email"] = location.Query().Get("nonce"), subject, email
	service.UserInfo = map[string]any{"sub": subject}
	return person.Visit("GET", "/auth/callback?code=c&state="+url.QueryEscape(location.Query().Get("state")), cookies...)
}

// enterWithSSO signs in at the service, and returns the status when that does not work.
func enterWithSSO(t *testing.T, app apptest.App, service *provider.Provider, subject string) (apptest.Person, int) {
	t.Helper()
	started := app.Visitor.Visit("GET", "/auth/login")
	done := back(t, service, app.Visitor, started.Header.Get("Location"), subject, started.Cookies())
	for _, cookie := range done.Cookies() {
		if cookie.Name == "session" {
			person := app.Visitor.At(cookie)
			var me api.Me
			person.Want(http.StatusOK, "GET", "/api/v1/me", "", &me)
			person.UserID = me.Id
			return person, done.StatusCode
		}
	}
	return apptest.Person{}, done.StatusCode
}

// An account has a password or single sign-on. The database refuses a second way.
func TestOneWayToSignIn(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	nora := register(app, "nora@example.com")
	const password = "INSERT INTO passwords VALUES ($1, 'other@example.com', 'hash', now())"
	const identity = "INSERT INTO identities (issuer, subject, user_id, is_admin) VALUES ('test', 'other', $1, false)"
	for name, test := range map[string]struct {
		sql string
		id  uuid.UUID
	}{
		"a password next to single sign-on": {password, app.Stranger.UserID},
		"single sign-on next to a password": {identity, nora.UserID},
		"single sign-on twice":              {identity, app.Stranger.UserID},
		"another way":                       {"UPDATE users SET signs_in_with = 'sso' WHERE id = $1", nora.UserID},
	} {
		_, err := db.InCore(t.Context(), app.Database, func(tx db.Tx) (any, error) { return tx.Exec(t.Context(), test.sql, test.id) })
		if err == nil {
			t.Errorf("%s: the database accepts it", name)
		}
	}
}

// proof goes to the sign-in service for a proof, and returns the answer at the end.
func proof(t *testing.T, service *provider.Provider, person apptest.Person, subject string) *http.Response {
	t.Helper()
	address, cookies := person.Start(account + "/proof/sso")
	return back(t, service, person, address, subject, cookies)
}

func TestProofFromTheSignInService(t *testing.T) {
	app, service := ssoApp(t, teams.Welcome{})
	isProven := func(person apptest.Person) bool { return accountOf(person).IsProven }
	nora, _ := enterWithSSO(t, app, service, "nora")
	if isProven(nora) {
		t.Error("the service did not say when it asked, but this counts as a recent sign-in")
	}
	service.IDToken["auth_time"] = time.Now().Unix()
	if asked, _ := enterWithSSO(t, app, service, "nora"); !isProven(asked) {
		t.Error("somebody who just signed in did not show who they are")
	}
	forgetProof(t, app)
	service.IDToken["auth_time"] = time.Now().Add(-time.Hour).Unix()
	if got := proof(t, service, nora, "nora").StatusCode; got != http.StatusForbidden || isProven(nora) {
		t.Errorf("the service did not ask: got status %d", got)
	}
	// Without asking, a sign-in through a service that is still open does not count either.
	if silent, _ := enterWithSSO(t, app, service, "nora"); isProven(silent) {
		t.Error("an old sign-in at the service counts as a recent one")
	}
	service.IDToken["auth_time"] = time.Now().Unix()
	enterWithSSO(t, app, service, "eve")
	for _, somebody := range []string{"eve", "somebody new"} {
		if got := proof(t, service, nora, somebody).StatusCode; got != http.StatusForbidden || isProven(nora) {
			t.Errorf("as %s: got status %d", somebody, got)
		}
	}
	if got := proof(t, service, nora, "nora"); got.StatusCode != http.StatusSeeOther || got.Header.Get("Location") != "/account" || !isProven(nora) {
		t.Errorf("got status %d, want that this is enough", got.StatusCode)
	}
	// Many services do not say when. Then asking for a new sign-in must be enough.
	forgetProof(t, app)
	delete(service.IDToken, "auth_time")
	if got := proof(t, service, nora, "nora").StatusCode; got != http.StatusSeeOther || !isProven(nora) {
		t.Errorf("without a time: got status %d, want that this is enough", got)
	}
}

func TestStartsOfAProofAreLimited(t *testing.T) {
	app, service := ssoApp(t, teams.Welcome{})
	app.StartJobs()
	nora, _ := enterWithSSO(t, app, service, "nora")
	const start = account + "/proof/sso"
	first, cookies := nora.Start(start)
	var refused api.Problem
	if got := register(app, "eve@example.com").Send("POST", start, "", &refused); got != http.StatusConflict || refused.Code != "has_password" {
		t.Errorf("with a password: got status %d and code %q", got, refused.Code)
	}
	got := together(310, func(int) int { return nora.Send("POST", start, "", nil) })
	if got[http.StatusOK] > 300 || got[http.StatusOK]+got[http.StatusTooManyRequests] != 310 {
		t.Errorf("got answers %v, want at most 300 starts", got)
	}
	if left := change(t, app, "DELETE FROM sign_in_starts"); left != 1 {
		t.Errorf("%d starts are saved, want only the last one", left)
	}
	if got := back(t, service, nora, first, "nora", cookies).StatusCode; got == http.StatusSeeOther {
		t.Error("a start that was replaced still works")
	}
}

// The session ends between the check of the request and saving the start.
func TestStartOfAProofAfterTheSession(t *testing.T) {
	app, service := ssoApp(t, teams.Welcome{})
	nora, _ := enterWithSSO(t, app, service, "nora")
	got := afterWaiting(t, app, func(tx db.Tx) error {
		_, err := auth.DeleteUserSessions(t.Context(), tx, nora.UserID)
		return err
	}, func() int { return nora.Send("POST", account+"/proof/sso", "", nil) })
	if got != http.StatusUnauthorized {
		t.Errorf("got status %d, want 401", got)
	}
}

// Somebody finds a browser where Nora is signed in, here and at the service. The browser can only
// say which start it has. What that start was for, and for whom, is in the database.
func TestStartCannotBecomeAProof(t *testing.T) {
	app, service := ssoApp(t, teams.Welcome{})
	nora, _ := enterWithSSO(t, app, service, "nora")
	eve, _ := enterWithSSO(t, app, service, "eve")
	forgetProof(t, app)

	started := nora.Visit("GET", "/auth/login")
	forged := *started.Cookies()[0]
	forged.Value = base64.RawURLEncoding.EncodeToString([]byte(`{"State":"s","Nonce":"n","Verifier":"v","Next":"/","For":"proof","User":"` + nora.UserID.String() + `"}`))
	if got := back(t, service, nora, started.Header.Get("Location"), "nora", []*http.Cookie{&forged}).StatusCode; got != http.StatusBadRequest {
		t.Errorf("a cookie with other content: got status %d, want 400", got)
	}
	address, _ := nora.Start(account + "/proof/sso")
	if query, err := url.ParseQuery(address); err != nil || query.Get("prompt") != "login" || query.Get("max_age") != "0" {
		t.Errorf("the service is not asked to check who is there: %s", address)
	}
	// Eve sends Nora the address with which they came back, or the other way round.
	_, ofEve := eve.Start(account + "/proof/sso")
	if got := back(t, service, nora, address, "nora", ofEve).StatusCode; got != http.StatusBadRequest {
		t.Errorf("in a browser with another start: got status %d", got)
	}
	other := signedIn(t, app, nora.UserID)
	for name, person := range map[string]apptest.Person{"by somebody else": eve, "by nobody": app.Visitor, "in another session": other} {
		address, cookies := nora.Start(account + "/proof/sso")
		if got := back(t, service, person, address, "nora", cookies).StatusCode; got != http.StatusForbidden {
			t.Errorf("%s: got status %d", name, got)
		}
	}
	forgetProof(t, app)
	// A start is for one browser, one session and one time.
	address, cookies := nora.Start(account + "/proof/sso")
	back(t, service, nora, address, "nora", cookies)
	forgetProof(t, app)
	if got := back(t, service, nora, address, "nora", cookies).StatusCode; got != http.StatusBadRequest || accountOf(nora).IsProven {
		t.Errorf("a second time: got status %d", got)
	}
}

// Between the check and the link, nothing else can change the account: a block would end the links
// that it finds, and this one would come after it.
func TestLinkForAnAddressBelongsToItsCheck(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	nora := register(app, "nora@example.com")
	asked := make(chan int, 1)
	other := afterWaiting(t, app, func(tx db.Tx) error {
		_, err := tx.Exec(t.Context(), "LOCK TABLE email_links IN SHARE ROW EXCLUSIVE MODE")
		go func() { asked <- nora.Send("POST", account+"/address", body("email", "new@example.com"), nil) }()
		time.Sleep(300 * time.Millisecond)
		return err
	}, func() int { return app.Admin.Send("DELETE", admin(nora, "/block"), "", nil) })
	if first := <-asked; first != http.StatusNoContent || other != http.StatusNoContent {
		t.Errorf("got answers %d and %d", first, other)
	}
	app.Mail.Wait("new@example.com", 1)
}

// The job that sends a link looks again who asked for it.
func TestNoLinkForSomebodyWhoIsBlocked(t *testing.T) {
	app := apptest.New(t)
	link, err := auth.CreateAdministrator(t.Context(), app.Database, "http://localhost", "nora@example.com")
	if err != nil {
		t.Fatal(err)
	}
	_, token, _ := strings.Cut(link, "#")
	nora := app.Visitor.Enter(useNew, body("token", token, "name", "Nora", "password", password))
	nora.Want(http.StatusNoContent, "POST", account+"/address", body("email", "new@example.com"), nil)
	change(t, app, "UPDATE users SET blocked_at = now() WHERE id = $1", nora.UserID)
	app.Visitor.Want(http.StatusNoContent, "POST", newAccount, body("email", "last@example.com"), nil)
	app.StartJobs()
	app.Mail.Wait("last@example.com", 1)
	time.Sleep(300 * time.Millisecond)
	if sent := app.Mail.To("new@example.com"); len(sent) != 0 {
		t.Errorf("got %v", sent)
	}
}

// An invitation is for whoever has the address. After a deletion that can be somebody else.
func TestDeletionEndsReceivedInvitations(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	nora, eve := register(app, "nora@example.com"), register(app, "eve@example.com")
	testdb.NewUser(t, app.Database, "eve", false) // another account, with the same address
	for want, person := range map[int]apptest.Person{http.StatusNotFound: nora, http.StatusOK: eve} {
		found := accountOf(person)
		app.Owner.Want(http.StatusNoContent, "POST", "invitations", invite(found.Email, "member"), nil)
		token := app.Mail.Wait(found.Email, 2).Token()
		person.Want(http.StatusNoContent, "POST", account+"/deletion", deletion(found.Teams[0].Id), nil)
		app.Visitor.Want(want, "POST", "/api/v1/invitation", body("token", token), nil)
	}
}

// inCore keeps a transaction open while something else happens.
func inCore(t *testing.T, app apptest.App, fn func(tx db.Tx) error) {
	t.Helper()
	if _, err := db.InCore(t.Context(), app.Database, func(tx db.Tx) (struct{}, error) { return struct{}{}, fn(tx) }); err != nil {
		t.Fatal(err)
	}
}

// afterWaiting starts something while a transaction is open for which it must wait. It returns the
// answer that comes after that transaction.
func afterWaiting(t *testing.T, app apptest.App, first func(tx db.Tx) error, act func() int) int {
	t.Helper()
	answer := make(chan int, 1)
	inCore(t, app, func(tx db.Tx) error {
		if err := first(tx); err != nil {
			return err
		}
		go func() { answer <- act() }()
		select {
		case early := <-answer:
			return fmt.Errorf("did not wait, and got answer %d", early)
		case <-time.After(400 * time.Millisecond):
			return nil
		}
	})
	return <-answer
}
