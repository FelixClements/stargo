package app_test

import (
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
	if found.Name != "Nora Jones" || !found.HasPassword || found.HasSso || !found.IsProven || len(found.Teams) != 1 || found.Teams[0].AfterDeletion != "goes" || len(found.Sessions) != 3 {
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
		{nora, "PUT", account + "/password", body("password", newPassword)}, {nora, "DELETE", account + "/password", ""},
		{nora, "POST", account + "/address", body("email", "eve@example.com")}, {nora, "PUT", account + "/address", body("token", token)},
		{nora, "POST", account + "/sso", ""}, {nora, "PUT", account + "/sso", ""}, {nora, "DELETE", account + "/sso", ""},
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
	nora.Want(http.StatusForbidden, "DELETE", account+"/sso", "", nil)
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
	nora.Want(http.StatusConflict, "DELETE", account+"/password", "", nil)
	app.Stranger.Want(http.StatusConflict, "PUT", account+"/password", body("password", newPassword), nil)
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
	if link != (api.NewAddress{Email: "new@example.com", NeedsPassword: false}) {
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

	// Somebody who makes an account with the address goes first.
	one.Want(http.StatusNoContent, "POST", account+"/address", body("email", "last@example.com"), nil)
	token, answer := app.Mail.Wait("last@example.com", 1).Token(), make(chan int, 1)
	inCore(t, app, func(tx db.Tx) error {
		if err := users.Lock(t.Context(), tx, "last@example.com"); err != nil {
			return err
		}
		go func() { answer <- one.Send("PUT", account+"/address", body("token", token), nil) }()
		select {
		case early := <-answer:
			return fmt.Errorf("did not wait, and got answer %d", early)
		case <-time.After(300 * time.Millisecond):
			return nil
		}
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
	config.AdminClaim, config.AdminValue = "groups", "admins"
	return apptest.NewWith(t, config, welcome), service
}

// back returns from the sign-in service as this subject, to the app that sent somebody there.
func back(t *testing.T, service *provider.Provider, person apptest.Person, address, subject string, cookies []*http.Cookie) *http.Response {
	t.Helper()
	location, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	service.IDToken["nonce"], service.IDToken["sub"], service.IDToken["email"] = location.Query().Get("nonce"), subject, subject+"@work.example"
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
			return app.Visitor.At(cookie), done.StatusCode
		}
	}
	return apptest.Person{}, done.StatusCode
}

func TestConnect(t *testing.T) {
	app, service := ssoApp(t, teams.Welcome{})
	app.StartJobs()
	nora, eve := register(app, "nora@example.com"), register(app, "eve@example.com")
	service.IDToken["auth_time"] = time.Now().Unix()
	taken, _ := enterWithSSO(t, app, service, "taken")
	taken.Want(http.StatusConflict, "DELETE", account+"/sso", "", nil)

	address, cookies := nora.Start(account + "/sso")
	if query, err := url.ParseQuery(address); err != nil || query.Get("prompt") != "login" || query.Get("max_age") != "0" {
		t.Errorf("the service is not asked to check who is there: %s", address)
	}
	// Eve sends Nora the address with which she came back from the service, or the other way round.
	_, ofEve := eve.Start(account + "/sso")
	for name, answer := range map[string]*http.Response{
		"in a browser that did not start":  back(t, service, nora, address, "eve", nil),
		"in a browser with another start":  back(t, service, nora, address, "eve", ofEve),
		"by somebody else":                 back(t, service, eve, address, "eve", cookies),
		"by nobody":                        back(t, service, app.Visitor, address, "eve", cookies),
		"with an account of somebody else": back(t, service, nora, address, "taken", cookies),
	} {
		if answer.StatusCode < 400 {
			t.Errorf("%s: got status %d", name, answer.StatusCode)
		}
	}
	nora.Want(http.StatusConflict, "PUT", account+"/sso", "", nil)

	// Nothing is connected before a yes, and only in the same session.
	if got := back(t, service, nora, address, "nora", cookies); got.StatusCode != http.StatusSeeOther || got.Header.Get("Location") != "/account" {
		t.Fatalf("got status %d to %s", got.StatusCode, got.Header.Get("Location"))
	}
	found := accountOf(nora)
	if found.HasSso || found.Waiting == nil || *found.Waiting != "nora@work.example" {
		t.Fatalf("got %+v, want an account that waits", found)
	}
	app.Visitor.Enter(signIn, body("email", "nora@example.com", "password", password)).Want(http.StatusConflict, "PUT", account+"/sso", "", nil)
	nora.Want(http.StatusNoContent, "PUT", account+"/sso", "", nil)
	nora.Want(http.StatusConflict, "PUT", account+"/sso", "", nil)
	app.Mail.Wait("nora@example.com", 2)
	if again, _ := enterWithSSO(t, app, service, "nora"); accountOf(again).Email != "nora@example.com" || !accountOf(again).HasSso {
		t.Errorf("got %+v, want the same account through the other way", accountOf(again))
	}

	// One way always stays, also when both go at the same moment.
	got := together(2, func(n int) int {
		return nora.Send("DELETE", account+[]string{"/sso", "/password"}[n], "", nil)
	})
	if got[http.StatusNoContent] != 1 || got[http.StatusConflict] != 1 {
		t.Errorf("got answers %v, want one refusal", got)
	}
}

// Two people prove the same account of single sign-on, and say yes at the same moment.
func TestConnectedOnlyOnce(t *testing.T) {
	app, service := ssoApp(t, teams.Welcome{})
	app.StartJobs()
	both := []apptest.Person{register(app, "nora@example.com"), register(app, "eve@example.com")}
	for _, person := range both {
		address, cookies := person.Start(account + "/sso")
		back(t, service, person, address, "same", cookies)
	}
	got := together(2, func(n int) int { return both[n].Send("PUT", account+"/sso", "", nil) })
	if got[http.StatusNoContent] != 1 || got[http.StatusConflict] != 1 {
		t.Errorf("got answers %v, want one connection", got)
	}
}

func TestProofFromTheSignInService(t *testing.T) {
	app, service := ssoApp(t, teams.Welcome{})
	app.StartJobs()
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
	address, cookies := nora.Start(account + "/proof/sso")
	service.IDToken["auth_time"] = time.Now().Add(-time.Hour).Unix()
	if got := back(t, service, nora, address, "nora", cookies).StatusCode; got != http.StatusForbidden || isProven(nora) {
		t.Errorf("the service did not ask: got status %d", got)
	}
	// Without asking, a sign-in through a service that is still open does not count either.
	if silent, _ := enterWithSSO(t, app, service, "nora"); isProven(silent) {
		t.Error("an old sign-in at the service counts as a recent one")
	}
	service.IDToken["auth_time"] = time.Now().Unix()
	if got := back(t, service, nora, address, "eve", cookies).StatusCode; got != http.StatusForbidden || isProven(nora) {
		t.Errorf("as somebody else: got status %d", got)
	}
	if got := back(t, service, nora, address, "nora", cookies).StatusCode; got != http.StatusSeeOther || !isProven(nora) {
		t.Errorf("got status %d, want that this is enough", got)
	}
	// Many services do not say when. Then asking for a new sign-in must be enough.
	forgetProof(t, app)
	delete(service.IDToken, "auth_time")
	if got := back(t, service, nora, address, "nora", cookies).StatusCode; got != http.StatusSeeOther || !isProven(nora) {
		t.Errorf("without a time: got status %d, want that this is enough", got)
	}

	// With that, Nora can add a password. The address must be theirs too.
	nora.Want(http.StatusNoContent, "POST", account+"/address", body("email", "nora@example.com"), nil)
	token := app.Mail.Wait("nora@example.com", 1).Token()
	var link api.NewAddress
	nora.Want(http.StatusOK, "POST", account+"/address/link", body("token", token), &link)
	if !link.NeedsPassword {
		t.Error("the page does not ask for a password")
	}
	nora.Want(http.StatusBadRequest, "PUT", account+"/address", body("token", token), nil)
	nora.Want(http.StatusNoContent, "PUT", account+"/address", body("token", token, "password", password), nil)
	if same := app.Visitor.Enter(signIn, body("email", "nora@example.com", "password", password)); accountOf(same).Teams[0] != accountOf(nora).Teams[0] {
		t.Error("the password made another account")
	}
}

// inCore keeps a transaction open while something else happens.
func inCore(t *testing.T, app apptest.App, fn func(tx db.Tx) error) {
	t.Helper()
	if _, err := db.InCore(t.Context(), app.Database, func(tx db.Tx) (struct{}, error) { return struct{}{}, fn(tx) }); err != nil {
		t.Fatal(err)
	}
}
