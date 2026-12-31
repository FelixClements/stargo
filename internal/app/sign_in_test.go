package app_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	wholeapp "example.com/myapp/internal/app"
	"example.com/myapp/internal/apptest"
	"example.com/myapp/internal/core/auth"
	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/testdb"
	"example.com/myapp/internal/core/users"
	"example.com/myapp/internal/gen/api"
)

const (
	signIn     = "/api/v1/sign-in/password"
	newAccount = "/api/v1/sign-in/new-account"
	forgotten  = "/api/v1/sign-in/forgotten-password"
	openLink   = "/api/v1/sign-in/link"
	useNew     = "/api/v1/sign-in/link/new-account"
	useReset   = "/api/v1/sign-in/link/new-password"
	password   = "a long password"
)

func body(pairs ...string) string {
	var fields []string
	for pair := range slices.Chunk(pairs, 2) {
		fields = append(fields, fmt.Sprintf("%q:%q", pair[0], pair[1]))
	}
	return "{" + strings.Join(fields, ",") + "}"
}

// register makes an account in the normal way.
func register(app apptest.App, email string) apptest.Person {
	app.Visitor.Want(http.StatusNoContent, "POST", newAccount, body("email", email), nil)
	token := app.Mail.Wait(email, 1).Token()
	return app.Visitor.Enter(useNew, body("token", token, "name", "Nora", "password", password))
}

// change runs a statement as core, to make something older or to look at a table.
func change(t *testing.T, app apptest.App, sql string, args ...any) int64 {
	t.Helper()
	count, err := db.InCore(t.Context(), app.Database, func(tx db.Tx) (int64, error) {
		tag, err := tx.Exec(t.Context(), sql, args...)
		return tag.RowsAffected(), err
	})
	if err != nil {
		t.Fatal(err)
	}
	return count
}

func TestNewAccount(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	app.Visitor.Want(http.StatusNoContent, "POST", newAccount, body("email", " Nora@Example.com"), nil)
	email := app.Mail.Wait("nora@example.com", 1)
	if !strings.Contains(email.Body, "http://localhost/link#") {
		t.Fatalf("the email has no link: %s", email.Body)
	}
	token := email.Token()

	// A mail scanner opens links too, so opening does not use it up.
	for range 2 {
		var link api.EmailLink
		app.Visitor.Want(http.StatusOK, "POST", openLink, body("token", token), &link)
		if link != (api.EmailLink{Email: "nora@example.com", NewAccount: true}) {
			t.Errorf("got %+v", link)
		}
	}
	for _, wrong := range []string{
		body("token", token, "name", "Nora", "password", "too short"), body("token", token, "name", "Nora", "password", strings.Repeat("x", 129)),
		body("token", token, "name", "  ", "password", password),
	} {
		app.Visitor.Want(http.StatusBadRequest, "POST", useNew, wrong, nil)
	}
	app.Visitor.Want(http.StatusNotFound, "POST", useReset, body("token", token, "password", password), nil)

	nora := app.Visitor.Enter(useNew, body("token", token, "name", " Nora  Smith ", "password", password))
	var me api.Me
	nora.Want(http.StatusOK, "GET", "/api/v1/me", "", &me)
	if me.Name != "Nora Smith" || me.Email != "nora@example.com" || me.IsAdmin || len(me.Teams) != 1 || me.Teams[0].Role != "owner" {
		t.Errorf("got %+v, want a user without rights in the app, with a team of their own", me)
	}
	app.Visitor.Want(http.StatusNotFound, "POST", useNew, body("token", token, "name", "Eve", "password", password), nil)
	app.Visitor.Want(http.StatusNotFound, "POST", openLink, body("token", token), nil)

	app.Visitor.Enter(signIn, body("email", "NORA@example.com ", "password", password))
	app.Visitor.Want(http.StatusForbidden, "POST", signIn, body("email", "nora@example.com", "password", password+" "), nil)

	// Again with the same address: the email tells it, and the page does not.
	app.Visitor.Want(http.StatusNoContent, "POST", newAccount, body("email", "nora@example.com"), nil)
	if again := app.Mail.Wait("nora@example.com", 2); again.Token() != "" || !strings.Contains(again.Body, "already have one") {
		t.Errorf("got email %q, want one that tells about the account", again.Body)
	}
}

func TestForgottenPassword(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	before := register(app, "nora@example.com")
	app.Visitor.Want(http.StatusNoContent, "POST", forgotten, body("email", "nora@example.com"), nil)
	app.Visitor.Want(http.StatusNoContent, "POST", forgotten, body("email", "nora@example.com"), nil)
	first, second := app.Mail.Wait("nora@example.com", 2).Token(), app.Mail.Wait("nora@example.com", 3).Token()
	app.Visitor.Want(http.StatusNotFound, "POST", useNew, body("token", first, "name", "Eve", "password", password), nil)

	after := app.Visitor.Enter(useReset, body("token", first, "password", "another long password"))
	if after.UserID != before.UserID {
		t.Error("the reset made another user")
	}
	before.Want(http.StatusUnauthorized, "GET", "/api/v1/me", "", nil)
	app.Visitor.Want(http.StatusForbidden, "POST", signIn, body("email", "nora@example.com", "password", password), nil)
	app.Visitor.Enter(signIn, body("email", "nora@example.com", "password", "another long password"))
	for _, used := range []string{first, second} {
		app.Visitor.Want(http.StatusNotFound, "POST", useReset, body("token", used, "password", password), nil)
	}
}

func TestOldLinksAndSessionsStopWorking(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	nora := register(app, "nora@example.com")
	app.Visitor.Want(http.StatusNoContent, "POST", forgotten, body("email", "nora@example.com"), nil)
	token := app.Mail.Wait("nora@example.com", 2).Token()
	if change(t, app, "UPDATE email_links SET expires_at = now() + interval '59 minutes' WHERE expires_at < now() + interval '61 minutes'") != 1 {
		t.Error("a reset link does not last one hour")
	}
	app.Visitor.Want(http.StatusOK, "POST", openLink, body("token", token), nil)
	change(t, app, "UPDATE email_links SET expires_at = now()")
	app.Visitor.Want(http.StatusNotFound, "POST", openLink, body("token", token), nil)
	app.Visitor.Want(http.StatusNotFound, "POST", useReset, body("token", token, "password", password), nil)

	change(t, app, "UPDATE sessions SET seen_at = now() - interval '6 days' WHERE user_id = $1", nora.UserID)
	nora.Want(http.StatusOK, "GET", "/api/v1/me", "", nil)
	if change(t, app, "UPDATE sessions SET seen_at = now() - interval '8 days' WHERE user_id = $1 AND seen_at > now() - interval '1 minute'", nora.UserID) != 1 {
		t.Error("using a session does not keep it alive")
	}
	nora.Want(http.StatusUnauthorized, "GET", "/api/v1/me", "", nil)
}

// together sends the same number of requests at the same moment and counts the answers.
func together(n int, send func(i int) int) map[int]int {
	var mu sync.Mutex
	var all sync.WaitGroup
	statuses, start := map[int]int{}, make(chan struct{})
	for i := range n {
		all.Go(func() {
			<-start
			status := send(i)
			mu.Lock()
			statuses[status]++
			mu.Unlock()
		})
	}
	close(start)
	all.Wait()
	return statuses
}

func TestLinkWorksOnceAtTheSameMoment(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	// Two links for the same address, each used by four people.
	var tokens []string
	for i := range 2 {
		app.Visitor.Want(http.StatusNoContent, "POST", newAccount, body("email", "nora@example.com"), nil)
		tokens = append(tokens, app.Mail.Wait("nora@example.com", i+1).Token())
	}
	got := together(8, func(i int) int {
		return app.Visitor.Send("POST", useNew, body("token", tokens[i%2], "name", "Nora", "password", password), nil)
	})
	if got[http.StatusNoContent] != 1 || got[http.StatusNotFound]+got[http.StatusConflict] != 7 {
		t.Errorf("got answers %v, want one account", got)
	}
	if count := change(t, app, "UPDATE users SET name = name WHERE email = 'nora@example.com'"); count != 1 {
		t.Errorf("got %d users, want 1", count)
	}
}

// Somebody who knows the old password signs in while the owner chooses a new one.
func TestResetEndsASignInAtTheSameMoment(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	register(app, "nora@example.com")
	old := password
	for i := range 5 {
		app.Visitor.From(fmt.Sprintf("192.0.2.%d", i+1)).Want(http.StatusNoContent, "POST", forgotten, body("email", "nora@example.com"), nil)
		token := app.Mail.Wait("nora@example.com", i+2).Token()
		next := fmt.Sprintf("long password number %d", i)
		together(6, func(n int) int {
			if n == 0 {
				return app.Visitor.Send("POST", useReset, body("token", token, "password", next), nil)
			}
			time.Sleep(time.Duration(n*15) * time.Millisecond)
			return app.Visitor.Send("POST", signIn, body("email", "nora@example.com", "password", old), nil)
		})
		// Only the session of the person with the link is left.
		if count := change(t, app, "DELETE FROM sessions USING passwords WHERE passwords.user_id = sessions.user_id"); count != 1 {
			t.Errorf("round %d: got %d sessions, want 1", i, count)
		}
		old = next
	}
}

func TestLimits(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	register(app, "nora@example.com")
	try := func(address, email, password string) int {
		return app.Visitor.From(address).Send("POST", signIn, body("email", email, "password", password), nil)
	}
	for _, email := range []string{"nora@example.com", "nobody@example.com"} {
		for range 10 {
			if got := try("2001:db8:1:1::1", email, "wrong"); got != http.StatusForbidden {
				t.Fatalf("got status %d, want 403", got)
			}
		}
		// The same visitor, with another address of the same network.
		if got := try("2001:db8:1:1::2", email, password); got != http.StatusTooManyRequests {
			t.Errorf("%s: got status %d for the 11th password, want 429", email, got)
		}
	}
	if got := try("2001:db8:2:1::1", "nora@example.com", password); got != http.StatusNoContent {
		t.Errorf("got status %d from another network, want 204: others can lock somebody out", got)
	}
	// The right password starts the count for this network again.
	for range 9 {
		try("192.0.2.7", "nora@example.com", "wrong")
	}
	try("192.0.2.7", "nora@example.com", password)
	if got := try("192.0.2.7", "nora@example.com", password); got != http.StatusNoContent {
		t.Errorf("got status %d after the right password, want 204", got)
	}

	// Many computers together. A new password by email still works.
	change(t, app, "UPDATE attempts SET count = 100")
	if got := try("192.0.2.200", "nora@example.com", password); got != http.StatusTooManyRequests {
		t.Errorf("got status %d after 100 attempts from everywhere, want 429", got)
	}
	change(t, app, "DELETE FROM attempts")
	nora := app.Visitor.From("192.0.2.201")
	for i := range 4 {
		want := http.StatusNoContent
		if i == 3 {
			want = http.StatusTooManyRequests
		}
		nora.Want(want, "POST", forgotten, body("email", "nora@example.com"), nil)
		nora.Want(want, "POST", forgotten, body("email", "nobody@example.com"), nil)
	}
	// Old counts do not matter any more.
	change(t, app, "UPDATE attempts SET resets_at = now()")
	nora.Want(http.StatusNoContent, "POST", forgotten, body("email", "nora@example.com"), nil)
}

// One computer goes on after it is refused, with every address of its connection. The owner of the
// account, somewhere else, must not notice it.
func TestOneComputerLocksNobodyOut(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	register(app, "nora@example.com")
	for name, address := range map[string]func(i int) string{
		"one address":               func(int) string { return "192.0.2.66" },
		"many networks of one site": func(i int) string { return fmt.Sprintf("2001:db8:1:%x::1", i) },
	} {
		wrong := together(150, func(i int) int {
			return app.Visitor.From(address(i)).Send("POST", signIn, body("email", "nora@example.com", "password", "wrong"), nil)
		})
		if wrong[http.StatusForbidden] != 10 || wrong[http.StatusTooManyRequests] != 140 {
			t.Errorf("%s: got answers %v, want 10 attempts", name, wrong)
		}
		asked := together(30, func(i int) int {
			return app.Visitor.From(address(i)).Send("POST", forgotten, body("email", "nora@example.com"), nil)
		})
		if asked[http.StatusNoContent] != 3 {
			t.Errorf("%s: got answers %v, want 3 emails", name, asked)
		}
	}
	owner := app.Visitor.From("192.0.2.1")
	owner.Enter(signIn, body("email", "nora@example.com", "password", password))
	owner.Want(http.StatusNoContent, "POST", forgotten, body("email", "nora@example.com"), nil)

	// Many networks together can stop a password. Choosing a new one makes it work again.
	change(t, app, "UPDATE attempts SET count = 100 WHERE count < 100")
	other := app.Visitor.From("192.0.2.2")
	other.Want(http.StatusTooManyRequests, "POST", signIn, body("email", "nora@example.com", "password", password), nil)
	token := app.Mail.Wait("nora@example.com", 8).Token()
	other.Enter(useReset, body("token", token, "password", "another long password"))
	other.Enter(signIn, body("email", "nora@example.com", "password", "another long password"))
}

// Everybody in an office has the same network address. Those who sign in do not use up its limit,
// and do not give more guesses to somebody there.
func TestSigningInDoesNotCount(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	register(app, "nora@example.com")
	office := app.Visitor.From("192.0.2.1")
	right := body("email", "nora@example.com", "password", password)
	office.Enter(signIn, right)
	change(t, app, "UPDATE attempts SET count = 99 WHERE count < 99")
	for range 3 {
		office.Enter(signIn, right)
	}
	office.Want(http.StatusForbidden, "POST", signIn, body("email", "nobody@example.com", "password", "wrong"), nil)
	office.Want(http.StatusTooManyRequests, "POST", signIn, body("email", "nobody@example.com", "password", "wrong"), nil)
	office.Want(http.StatusTooManyRequests, "POST", signIn, right, nil)
}

// Nobody can find out who has an account: not from the answer, and not from how long it takes.
func TestAnswersDoNotTellWhoHasAnAccount(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	register(app, "nora@example.com")
	took := map[string][]time.Duration{}
	for i := range 16 {
		from := app.Visitor.From(fmt.Sprintf("192.0.2.%d", i+1))
		for _, email := range []string{"nora@example.com", "nobody@example.com"} {
			var problem api.Problem
			start := time.Now()
			from.Want(http.StatusForbidden, "POST", signIn, body("email", email, "password", "wrong password"), &problem)
			took[email] = append(took[email], time.Since(start))
			if problem.Code != "wrong_password" || problem.Title != "The email address or the password is not right." {
				t.Errorf("%s: got %+v", email, problem)
			}
		}
	}
	for _, times := range took {
		slices.Sort(times)
	}
	// Slow answers come from a busy computer, so this compares fast ones.
	known, unknown := took["nora@example.com"][3], took["nobody@example.com"][3]
	t.Logf("a wrong password takes %v with an account and %v without", known, unknown)
	if known > unknown*3/2 || unknown > known*3/2 {
		t.Errorf("a wrong password takes %v with an account and %v without", known, unknown)
	}
	for _, path := range []string{newAccount, forgotten} {
		for _, email := range []string{"nora@example.com", "nobody@example.com"} {
			app.Visitor.Want(http.StatusNoContent, "POST", path, body("email", email), nil)
		}
	}
	// Only a reset for an unknown address sends nothing. The others arrive, also the last one.
	app.Mail.Wait("nora@example.com", 3)
	app.Mail.Wait("nobody@example.com", 1)
	time.Sleep(200 * time.Millisecond)
	if got := len(app.Mail.To("nobody@example.com")); got != 1 {
		t.Errorf("got %d emails to somebody without an account, want 1", got)
	}
}

func TestSameAddressIsNotTheSamePerson(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	// The administrator signs in with single sign-on. Somebody makes an account with that address.
	other := register(app, "admin@example.com")
	var me api.Me
	other.Want(http.StatusOK, "GET", "/api/v1/me", "", &me)
	if me.Id == app.Admin.UserID || me.IsAdmin {
		t.Error("an account with a password took over the one of single sign-on")
	}
	// And the other way round.
	nora := register(app, "nora@example.com")
	if later := testdb.NewUser(t, app.Database, "nora", true); later.UserID == nora.UserID {
		t.Error("an account of single sign-on took over the one with a password")
	}
}

// A link from the time when everybody could make an account.
func TestSignUpLinkEndsWithOpenSignUp(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	app.Visitor.Want(http.StatusNoContent, "POST", newAccount, body("email", "nora@example.com"), nil)
	token := app.Mail.Wait("nora@example.com", 1).Token()
	t.Setenv("NEW_USERS", "shared-team")
	later := app.Visitor.With(restarted(t, app, auth.Config{Email: true, Mail: true, EmailSession: time.Hour}, teams.LoadConfig(config.NewEnv())))
	later.Want(http.StatusNotFound, "POST", openLink, body("token", token), nil)
	later.Want(http.StatusNotFound, "POST", useNew, body("token", token, "name", "Eve", "password", password), nil)
	app.Visitor.Want(http.StatusOK, "POST", openLink, body("token", token), nil)
}

// restarted is the same app with other settings.
func restarted(t *testing.T, app apptest.App, who auth.Config, welcome teams.Welcome) http.Handler {
	t.Helper()
	settings := config.Config{PublicURL: "http://localhost"}
	handler, err := wholeapp.NewHandler(settings, app.Database, auth.New(settings, who, welcome, app.Database, app.Queue), welcome, app.Queue)
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

// An address makes somebody administrator only when it is certain that it is theirs.
func TestAddressForMoreRights(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	register(app, "nora@example.com")
	find := func(typed string) error {
		_, err := db.InCore(t.Context(), app.Database, func(tx db.Tx) (users.Person, error) { return users.FindForRights(t.Context(), tx, typed) })
		return err
	}
	for _, typed := range []string{"Nora@example.com", "stranger@example.com", app.Stranger.UserID.String()} {
		if err := find(typed); err != nil {
			t.Errorf("%s: %v", typed, err)
		}
	}
	for _, unsure := range []string{"NULL", "false"} {
		change(t, app, "UPDATE identities SET email_verified = "+unsure+" WHERE subject = 'stranger'")
		if err := find("stranger@example.com"); err == nil || !strings.Contains(err.Error(), app.Stranger.UserID.String()) {
			t.Errorf("%s: got error %v, want one with the ID", unsure, err)
		}
		if err := find(app.Stranger.UserID.String()); err != nil {
			t.Error(err)
		}
	}
	if err := find("nobody@example.com"); err == nil {
		t.Error("found somebody who does not exist")
	}
}

func TestFirstAdministrator(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	link, err := auth.CreateAdministrator(t.Context(), app.Database, "http://localhost", "Boss@example.com")
	if err != nil {
		t.Fatal(err)
	}
	_, token, _ := strings.Cut(link, "http://localhost/link#")
	boss := app.Visitor.Enter(useNew, body("token", token, "name", "Boss", "password", password))
	var me api.Me
	boss.Want(http.StatusOK, "GET", "/api/v1/me", "", &me)
	if !me.IsAdmin || me.Email != "boss@example.com" {
		t.Errorf("got %+v, want an administrator", me)
	}
	if _, err := auth.CreateAdministrator(t.Context(), app.Database, "http://localhost", "boss@example.com"); err == nil {
		t.Error("a second account with the same address")
	}
}

func TestWhatIsOffDoesNotExist(t *testing.T) {
	needs := map[string]string{
		signIn: "email", forgotten: "email", openLink: "email", useNew: "email", useReset: "email", "/api/v1/invitation/new-account": "email",
		newAccount: "sign-up", "invitations": "mail", "/auth/login": "sso", "/auth/callback": "sso",
		"/api/v1/account/proof/password": "email", "/api/v1/account/address": "email", "/api/v1/account/address/link": "email",
	}
	for name, test := range map[string]struct {
		config auth.Config
		has    []string
	}{
		"sso":              {auth.Config{SSO: true, SignUp: true}, []string{"sso"}},
		"sso with mail":    {auth.Config{SSO: true, Mail: true}, []string{"sso", "mail"}},
		"email, invite":    {auth.Config{Email: true, Mail: true}, []string{"email", "mail"}},
		"email, open":      {auth.Config{Email: true, SignUp: true, Mail: true}, []string{"email", "sign-up", "mail"}},
		"both, and invite": {auth.Config{SSO: true, Email: true, Mail: true}, []string{"sso", "email", "mail"}},
	} {
		t.Run(name, func(t *testing.T) {
			app := apptest.NewWith(t, test.config, teams.Welcome{})
			for path, need := range needs {
				method := "POST"
				if need == "sso" {
					continue // these are not in the contract: see below
				}
				got := app.Owner.Send(method, path, "{}", nil)
				if exists := got == http.StatusBadRequest; exists != slices.Contains(test.has, need) || !exists && got != http.StatusNotFound && got != http.StatusMethodNotAllowed {
					t.Errorf("%s: got status %d", path, got)
				}
			}
			for _, path := range []string{"/auth/login", "/auth/callback"} {
				if got := app.Owner.Visit("GET", path).StatusCode; (got != http.StatusNotFound) != test.config.SSO {
					t.Errorf("%s: got status %d", path, got)
				}
			}
			var options api.SignInOptions
			app.Visitor.Want(http.StatusOK, "GET", "/api/v1/sign-in", "", &options)
			has := func(need string) bool { return slices.Contains(test.has, need) }
			if want := (api.SignInOptions{Sso: has("sso"), Email: has("email"), SignUp: has("sign-up"), Mail: has("mail")}); options != want {
				t.Errorf("got %+v, want %+v", options, want)
			}
		})
	}
}

func TestInvitedAccount(t *testing.T) {
	app := apptest.NewWith(t, auth.Config{Email: true, Mail: true, EmailSession: time.Hour}, teams.Welcome{})
	app.StartJobs()
	app.Manager.Want(http.StatusNoContent, "POST", "invitations", body("email", "Nora@example.com", "role", "manager"), nil)
	token := app.Mail.Wait("nora@example.com", 1).Token()
	var invitation api.OpenInvitation
	app.Visitor.Want(http.StatusOK, "POST", "/api/v1/invitation", body("token", token), &invitation)
	if want := (api.OpenInvitation{Team: "owner", InvitedBy: "manager", Role: "manager", Email: "nora@example.com"}); invitation != want {
		t.Errorf("got %+v, want %+v", invitation, want)
	}
	create := body("token", token, "name", "Nora", "password", password)
	got := together(4, func(int) int { return app.Visitor.Send("POST", "/api/v1/invitation/new-account", create, nil) })
	if got[http.StatusNoContent] != 1 || got[http.StatusNotFound]+got[http.StatusConflict] != 3 {
		t.Errorf("got answers %v, want one account", got)
	}
	nora := app.Visitor.Enter(signIn, body("email", "nora@example.com", "password", password))
	var me api.Me
	nora.Want(http.StatusOK, "GET", "/api/v1/me", "", &me)
	if len(me.Teams) != 1 || me.Teams[0].Id != app.Owner.Team || me.Teams[0].Role != "manager" {
		t.Errorf("got teams %+v, want only the one of the invitation", me.Teams)
	}
	app.Visitor.Want(http.StatusNotFound, "POST", "/api/v1/invitation", body("token", token), nil)

	// Somebody who has an account signs in first.
	app.Stranger.InOwnTeam(app).Want(http.StatusNoContent, "POST", "invitations", body("email", "nora@example.com", "role", "member"), nil)
	second := app.Mail.Wait("nora@example.com", 2).Token()
	app.Visitor.Want(http.StatusConflict, "POST", "/api/v1/invitation/new-account", body("token", second, "name", "Eve", "password", password), nil)
	var joined api.JoinedTeam
	nora.Want(http.StatusOK, "POST", "/api/v1/invitation/accept", body("token", second), &joined)
	if joined.TeamId == uuid.Nil || joined.TeamId == app.Owner.Team {
		t.Errorf("joined team %s", joined.TeamId)
	}
}
