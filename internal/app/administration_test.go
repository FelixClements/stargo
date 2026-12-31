package app_test

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/apptest"
	"example.com/myapp/internal/core/auth"
	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/users"
	"example.com/myapp/internal/gen/api"
)

func admin(person apptest.Person, what string) string {
	return "/api/v1/admin/users/" + person.UserID.String() + what
}

// grant gives rights of the app itself, as the command on the server does.
func grant(t *testing.T, app apptest.App, person apptest.Person) {
	t.Helper()
	inCore(t, app, func(tx db.Tx) error { return users.MakeAdministrator(t.Context(), tx, person.UserID) })
}

func TestBlock(t *testing.T) {
	app, service := ssoApp(t, teams.Welcome{})
	app.StartJobs()
	nora := register(app, "nora@example.com")
	app.Visitor.Want(http.StatusNoContent, "POST", forgotten, body("email", "nora@example.com"), nil)
	reset := app.Mail.Wait("nora@example.com", 2).Token()
	nora.Want(http.StatusNoContent, "POST", account+"/address", body("email", "new@example.com"), nil)
	address := app.Mail.Wait("new@example.com", 1).Token()
	nora.InOwnTeam(app).Want(http.StatusNoContent, "POST", "invitations", invite("friend@example.com", "owner"), nil)
	sent := app.Mail.Wait("friend@example.com", 1).Token()
	app.Owner.Want(http.StatusNoContent, "POST", "invitations", invite("nora@example.com", "member"), nil)
	received := app.Mail.Wait("nora@example.com", 3).Token()
	worker, _ := enterWithSSO(t, app, service, "worker")
	var me api.Me
	worker.Want(http.StatusOK, "GET", "/api/v1/me", "", &me)
	worker.UserID = me.Id

	for _, person := range []apptest.Person{nora, worker} {
		app.Admin.Want(http.StatusNoContent, "PUT", admin(person, "/block"), "", nil)
		app.Admin.Want(http.StatusNoContent, "PUT", admin(person, "/block"), "", nil)
		person.Want(http.StatusUnauthorized, "GET", "/api/v1/me", "", nil)
	}
	var refused api.Problem
	if got := app.Visitor.Send("POST", signIn, body("email", "nora@example.com", "password", password), &refused); got != http.StatusForbidden || refused.Code != "account_blocked" {
		t.Errorf("got status %d and %+v", got, refused)
	}
	app.Visitor.Want(http.StatusForbidden, "POST", signIn, body("email", "nora@example.com", "password", newPassword), &refused)
	if refused.Code != "wrong_password" {
		t.Errorf("somebody without the password hears about the block: %+v", refused)
	}
	if _, status := enterWithSSO(t, app, service, "worker"); status != http.StatusForbidden {
		t.Errorf("single sign-on: got status %d, want 403", status)
	}
	app.Visitor.Want(http.StatusNotFound, "POST", useReset, body("token", reset, "password", newPassword), nil)
	app.Visitor.Want(http.StatusNotFound, "POST", "/api/v1/invitation", body("token", sent), nil)

	// Starting again with the same address, through each way.
	app.Visitor.Want(http.StatusNoContent, "POST", forgotten, body("email", "nora@example.com"), nil)
	if email := app.Mail.Wait("nora@example.com", 4); email.Token() != "" {
		t.Errorf("somebody who is blocked gets a new link: %s", email.Body)
	}
	app.Visitor.Want(http.StatusConflict, "POST", "/api/v1/invitation/new-account", body("token", received, "name", "Nora", "password", password), nil)
	app.Visitor.Want(http.StatusNoContent, "POST", newAccount, body("email", "worker@work.example"), nil)
	app.Visitor.Want(http.StatusForbidden, "POST", useNew, body("token", app.Mail.Wait("worker@work.example", 1).Token(), "name", "Worker", "password", password), nil)

	app.Admin.Want(http.StatusNoContent, "DELETE", admin(nora, "/block"), "", nil)
	back := app.Visitor.Enter(signIn, body("email", "nora@example.com", "password", password))
	back.Want(http.StatusNotFound, "PUT", account+"/address", body("token", address), nil)
	app.Admin.Want(http.StatusNotFound, "PUT", "/api/v1/admin/users/"+uuid.NewString()+"/block", "", nil)

	// A session that is still there does not work either, and there is no way to make one.
	change(t, app, "UPDATE users SET blocked_at = now() WHERE id = $1", nora.UserID)
	back.Want(http.StatusUnauthorized, "GET", "/api/v1/me", "", nil)
	_, err := db.InCore(t.Context(), app.Database, func(tx db.Tx) (string, error) {
		return auth.CreateSession(t.Context(), tx, nora.UserID, time.Hour, time.Now(), "")
	})
	if !errors.Is(err, users.ErrBlocked) {
		t.Errorf("a session for somebody who is blocked: got %v", err)
	}
}

// Whatever somebody is doing when they are blocked, it stops: here the administrator is a moment
// earlier, and everything must wait for that.
func TestBlockedAtTheSameMoment(t *testing.T) {
	app, service := ssoApp(t, teams.Welcome{})
	app.StartJobs()
	worker, _ := enterWithSSO(t, app, service, "worker")
	for name, prepare := range map[string]func(person apptest.Person, email string) func() int{
		"signs in": func(_ apptest.Person, email string) func() int {
			return func() int { return app.Visitor.Send("POST", signIn, body("email", email, "password", password), nil) }
		},
		"chooses a new password": func(_ apptest.Person, email string) func() int {
			app.Visitor.Want(http.StatusNoContent, "POST", forgotten, body("email", email), nil)
			token := app.Mail.Wait(email, 2).Token()
			return func() int {
				return app.Visitor.Send("POST", useReset, body("token", token, "password", newPassword), nil)
			}
		},
		"accepts an invitation": func(person apptest.Person, email string) func() int {
			app.Owner.Want(http.StatusNoContent, "POST", "invitations", invite(email, "owner"), nil)
			token := app.Mail.Wait(email, 2).Token()
			return func() int { return person.Send("POST", "/api/v1/invitation/accept", accept(token), nil) }
		},
		"invites somebody": func(person apptest.Person, _ string) func() int {
			person = person.InOwnTeam(app)
			return func() int { return person.Send("POST", "invitations", invite("friend@example.com", "owner"), nil) }
		},
		"makes a team": func(person apptest.Person, _ string) func() int {
			return func() int { return person.Send("POST", "/api/v1/teams", body("name", "Another"), nil) }
		},
		"changes the password": func(person apptest.Person, _ string) func() int {
			return func() int { return person.Send("PUT", account+"/password", body("password", newPassword), nil) }
		},
		"shows who they are": func(person apptest.Person, _ string) func() int {
			return func() int { return person.Send("POST", account+"/proof/password", body("password", password), nil) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			email := uuid.NewString() + "@example.com"
			person := register(app, email)
			act, answer := prepare(person, email), make(chan int, 1)
			inCore(t, app, func(tx db.Tx) error {
				if err := users.LockAccounts(t.Context(), tx); err != nil {
					return err
				}
				if err := auth.Block(t.Context(), tx, person.UserID); err != nil {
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
			if got := <-answer; got != http.StatusForbidden && got != http.StatusUnauthorized {
				t.Errorf("got answer %d, want a refusal", got)
			}
			left := change(t, app, "DELETE FROM sessions WHERE user_id = $1", person.UserID) +
				change(t, app, "DELETE FROM invitations WHERE invited_by = $1", person.UserID) +
				change(t, app, "DELETE FROM team_members WHERE user_id = $1 AND team_id = $2", person.UserID, app.Owner.Team)
			if left != 0 {
				t.Errorf("%d things of this person are left", left)
			}
		})
	}
	// The same, but at any moment, and with single sign-on too.
	var me api.Me
	worker.Want(http.StatusOK, "GET", "/api/v1/me", "", &me)
	worker.UserID = me.Id
	for i := range 8 {
		started := app.Visitor.Visit("GET", "/auth/login")
		together(2, func(n int) int {
			if n == 0 {
				time.Sleep(time.Duration(i) * time.Millisecond)
				return app.Admin.Send("PUT", admin(worker, "/block"), "", nil)
			}
			return back(t, service, app.Visitor, started.Header.Get("Location"), "worker", started.Cookies()).StatusCode
		})
		if left := change(t, app, "DELETE FROM sessions WHERE user_id = $1", worker.UserID); left != 0 {
			t.Errorf("round %d: %d sessions are left", i, left)
		}
		app.Admin.Want(http.StatusNoContent, "DELETE", admin(worker, "/block"), "", nil)
	}
}

func TestAdministratorsOnlyManageAccounts(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	nora := register(app, "nora@example.com")
	var found api.UserDetails
	app.Admin.Want(http.StatusOK, "GET", admin(nora, ""), "", &found)
	if !found.HasPassword || found.HasSso || !found.IsAddressChecked || found.Sessions != 1 || len(found.Teams) != 1 || found.IsAdmin {
		t.Errorf("got %+v", found)
	}
	// The address of somebody else, typed at a careless sign-in service.
	change(t, app, "UPDATE identities SET email_verified = NULL WHERE subject = 'stranger'")
	app.Admin.Want(http.StatusOK, "GET", admin(app.Stranger, ""), "", &found)
	if found.IsAddressChecked {
		t.Error("the page does not warn about an address that nobody checked")
	}
	app.Admin.Want(http.StatusNotFound, "GET", "members", "", nil)

	app.Admin.Want(http.StatusNoContent, "PUT", admin(nora, "/administrator"), "", nil)
	nora.Want(http.StatusOK, "GET", admin(app.Admin, ""), "", &found)
	if !found.IsAdminBySso {
		t.Errorf("got %+v, want rights from single sign-on", found)
	}
	nora.Want(http.StatusConflict, "DELETE", admin(app.Admin, "/administrator"), "", nil)
	nora.Want(http.StatusNoContent, "DELETE", admin(app.Admin, "/sessions"), "", nil)
	app.Admin.Want(http.StatusUnauthorized, "GET", "/api/v1/me", "", nil)
	app.Admin.Want(http.StatusUnauthorized, "PUT", admin(nora, "/block"), "", nil)
}

func TestLastAdministrator(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	// The only one has rights from single sign-on. Then that one counts.
	app.Admin.Want(http.StatusConflict, "PUT", admin(app.Admin, "/block"), "", nil)
	app.Admin.Want(http.StatusConflict, "POST", account+"/deletion", deletion(app.Admin.InOwnTeam(app).Team), nil)

	// Next to somebody with rights of the app, it does not: it can be gone tomorrow.
	app.Admin.Want(http.StatusNoContent, "PUT", admin(app.Owner, "/administrator"), "", nil)
	stepDown := func(want int) {
		t.Helper()
		app.Owner.Want(want, "DELETE", admin(app.Owner, "/administrator"), "", nil)
	}
	stepDown(http.StatusConflict)
	app.Owner.Want(http.StatusConflict, "PUT", admin(app.Owner, "/block"), "", nil)
	// Somebody who cannot sign in does not count, and neither does somebody who is blocked.
	grant(t, app, app.Manager)
	change(t, app, "DELETE FROM identities WHERE subject = 'manager'")
	stepDown(http.StatusConflict)
	grant(t, app, app.Member)
	app.Admin.Want(http.StatusNoContent, "PUT", admin(app.Member, "/block"), "", nil)
	stepDown(http.StatusConflict)
	app.Admin.Want(http.StatusForbidden, "PUT", admin(app.Member, "/administrator"), "", nil)
	app.Admin.Want(http.StatusNoContent, "DELETE", admin(app.Member, "/block"), "", nil)
	stepDown(http.StatusNoContent)

	// Whoever takes rights away from somebody else is still there. So a mistake can be undone.
	app.Admin.Want(http.StatusNoContent, "DELETE", admin(app.Manager, "/administrator"), "", nil)
	app.Admin.Want(http.StatusNoContent, "DELETE", admin(app.Member, "/administrator"), "", nil)
	app.Admin.Want(http.StatusNoContent, "PUT", admin(app.Owner, "/administrator"), "", nil)
	app.Admin.Want(http.StatusNoContent, "PUT", admin(app.Owner, "/block"), "", nil)
}

// Without single sign-on, this person still has a password, but no rights.
func TestLastAdministratorDisconnects(t *testing.T) {
	app, service := ssoApp(t, teams.Welcome{})
	app.StartJobs()
	change(t, app, "UPDATE identities SET is_admin = false")
	nora := register(app, "nora@example.com")
	service.IDToken["groups"] = []string{"admins"}
	address, cookies := nora.Start(account + "/sso")
	back(t, service, nora, address, "nora", cookies)
	nora.Want(http.StatusNoContent, "PUT", account+"/sso", "", nil)
	nora.Want(http.StatusConflict, "DELETE", account+"/sso", "", nil)
	grant(t, app, app.Owner)
	nora.Want(http.StatusNoContent, "DELETE", account+"/sso", "", nil)
}

// Somebody signs in at the moment that an administrator ends their sessions.
func TestSessionThatStartsWhileTheOthersEnd(t *testing.T) {
	app := apptest.New(t)
	var token string
	answer := make(chan int, 1)
	inCore(t, app, func(tx db.Tx) (err error) {
		if token, err = auth.CreateSession(t.Context(), tx, app.Member.UserID, time.Hour, time.Now(), ""); err != nil {
			return err
		}
		go func() { answer <- app.Admin.Send("DELETE", admin(app.Member, "/sessions"), "", nil) }()
		time.Sleep(300 * time.Millisecond)
		return nil
	})
	if got := <-answer; got != http.StatusNoContent {
		t.Errorf("got status %d", got)
	}
	app.Visitor.At(&http.Cookie{Value: token}).Want(http.StatusUnauthorized, "GET", "/api/v1/me", "", nil)
}

// Two administrators take each other's rights or account away, or their own, at the same moment.
func TestTwoAdministratorsAtTheSameMoment(t *testing.T) {
	app := apptest.New(t)
	change(t, app, "UPDATE identities SET is_admin = false")
	both := []apptest.Person{app.Owner, app.Stranger}
	for name, act := range map[string]func(own, other apptest.Person) (method, path, body string){
		"block each other": func(_, other apptest.Person) (string, string, string) { return "PUT", admin(other, "/block"), "" },
		"demote each other": func(_, other apptest.Person) (string, string, string) {
			return "DELETE", admin(other, "/administrator"), ""
		},
		"step down": func(own, _ apptest.Person) (string, string, string) {
			return "DELETE", admin(own, "/administrator"), ""
		},
	} {
		for i := range 5 {
			for n, person := range both {
				change(t, app, "UPDATE users SET blocked_at = NULL WHERE id = $1", person.UserID)
				grant(t, app, person)
				both[n] = signedIn(t, app, person.UserID)
			}
			got := together(2, func(n int) int {
				method, path, body := act(both[n], both[1-n])
				return both[n].Send(method, path, body, nil)
			})
			left := change(t, app, "UPDATE users SET name = name WHERE blocked_at IS NULL AND id IN (SELECT user_id FROM administrators)")
			if got[http.StatusNoContent] != 1 || left != 1 {
				t.Errorf("%s, round %d: got answers %v and %d administrators, want one of each", name, i, got, left)
			}
		}
	}
}

func TestManyUsers(t *testing.T) {
	app := apptest.New(t)
	change(t, app, `INSERT INTO users (id, email, name, created_at, updated_at)
		SELECT gen_random_uuid(), 'person' || n || '@example.com', 'Person ' || lpad(n::text, 5, '0'), now(), now() FROM generate_series(1, 10000) AS n`)
	list := func(query string) api.UserTable {
		t.Helper()
		var found api.UserTable
		start := time.Now()
		app.Admin.Want(http.StatusOK, "GET", "/api/v1/admin/users?"+query, "", &found)
		if took := time.Since(start); took > time.Second {
			t.Errorf("%s took %v", query, took)
		}
		return found
	}
	if found := list("search=person&page=400"); found.Count != 10000 || len(found.Users) != 25 || found.Users[24].Name != "Person 10000" {
		t.Errorf("got %d users on the last page of %d", len(found.Users), found.Count)
	}
	for _, search := range []string{"PERSON%2000042", "person42@example", list("search=person42@").Users[0].Id.String()} {
		if found := list("search=" + search); found.Count != 1 || found.Users[0].Email != "person42@example.com" {
			t.Errorf("%s: got %+v", search, found)
		}
	}
	if found := list("search=%25"); found.Count != 0 {
		t.Errorf("the sign %% finds %d users", found.Count)
	}
	if found := list("search=admin"); found.Count != 1 || !found.Users[0].IsAdmin || found.Users[0].IsBlocked {
		t.Errorf("got %+v", found)
	}
}

// With a team for everybody, teams from before that setting can still invite strangers.
func TestOtherTeams(t *testing.T) {
	const teamsPath = "/api/v1/admin/teams"
	app := apptest.New(t)
	app.Admin.Want(http.StatusNotFound, "GET", teamsPath, "", nil)
	t.Setenv("NEW_USERS", "shared-team")
	welcome := teams.LoadConfig(config.NewEnv())
	inCore(t, app, func(tx db.Tx) error { return welcome.NewUser(t.Context(), tx, app.Stranger.UserID, "stranger") })
	handler := restarted(t, app, apptest.Everything, welcome)
	boss := app.Admin.With(handler)

	var found api.TeamTable
	boss.Want(http.StatusOK, "GET", teamsPath+"?search=OWN", "", &found)
	if found.Count != 1 || found.Teams[0].Id != app.Owner.Team || found.Teams[0].People != 4 {
		t.Fatalf("got %+v, want the team of the owner", found)
	}
	boss.Want(http.StatusOK, "GET", teamsPath+"?search=everyone", "", &found)
	if found.Count != 0 || len(found.Teams) != 0 {
		t.Errorf("the shared team is one of the others: %+v", found)
	}
	boss.Want(http.StatusNoContent, "DELETE", teamsPath+"/"+app.Owner.Team.String(), "", nil)
	app.Owner.Want(http.StatusNotFound, "GET", "members", "", nil)
	boss.Want(http.StatusNotFound, "DELETE", teamsPath+"/"+app.Owner.Team.String(), "", nil)
	var me api.Me
	app.Stranger.With(handler).Want(http.StatusOK, "GET", "/api/v1/me", "", &me)
	for _, team := range me.Teams {
		if team.Name == "Everyone" {
			boss.Want(http.StatusConflict, "DELETE", teamsPath+"/"+team.Id.String(), "", nil)
		}
	}
	// The last person in the shared team deletes their account. The next one starts it again.
	if !me.SharedTeam {
		t.Error("the page does not know that everybody is in one team")
	}
	var ids []uuid.UUID
	for _, team := range me.Teams {
		ids = append(ids, team.Id)
	}
	app.Stranger.With(handler).Want(http.StatusNoContent, "POST", account+"/deletion", deletion(ids...), nil)
	inCore(t, app, func(tx db.Tx) error { return welcome.NewUser(t.Context(), tx, app.Member.UserID, "member") })
	app.Member.With(handler).Want(http.StatusOK, "GET", "/api/v1/me", "", &me)
	if len(me.Teams) != 2 || me.Teams[0].Name != "Everyone" || me.Teams[0].Role != "owner" {
		t.Errorf("got teams %+v", me.Teams)
	}
}
