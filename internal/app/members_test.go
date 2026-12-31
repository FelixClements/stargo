package app_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/apptest"
	"example.com/myapp/internal/core/auth"
	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/members"
	"example.com/myapp/internal/core/problem"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/users"
	"example.com/myapp/internal/gen/api"
)

func invite(email, role string) string { return fmt.Sprintf(`{"email":%q,"role":%q}`, email, role) }

func role(role string) string { return fmt.Sprintf(`{"role":%q}`, role) }

func accept(token string) string { return fmt.Sprintf(`{"token":%q}`, token) }

func member(person apptest.Person) string { return "members/" + person.UserID.String() }

// people returns the roles of everybody in the team, by name.
func people(t *testing.T, person apptest.Person) map[string]string {
	t.Helper()
	var list api.TeamMembers
	person.Want(http.StatusOK, "GET", "members", "", &list)
	roles := map[string]string{}
	for _, one := range list.Members {
		roles[one.Name] = string(one.Role)
	}
	return roles
}

func TestInvitation(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	app.Manager.Want(http.StatusNoContent, "POST", "invitations", invite(" Stranger@Example.com", "manager"), nil)
	email := app.Mail.Wait("stranger@example.com", 1)
	if !strings.Contains(email.Body, "manager invites you to the team owner.") || !strings.Contains(email.Body, "http://localhost/invitation#") {
		t.Errorf("got email %s", email.Body)
	}
	token := email.Token()

	// Only the invited person can use the link.
	app.Visitor.Want(http.StatusUnauthorized, "POST", "/api/v1/invitation/accept", accept(token), nil)
	app.Admin.Want(http.StatusForbidden, "POST", "/api/v1/invitation/accept", accept(token), nil)
	app.Stranger.Want(http.StatusNotFound, "GET", "members", "", nil)
	change(t, app, "UPDATE identities SET email_verified = false WHERE subject = 'stranger'")
	app.Stranger.Want(http.StatusForbidden, "POST", "/api/v1/invitation/accept", accept(token), nil)
	change(t, app, "UPDATE identities SET email_verified = NULL WHERE subject = 'stranger'")
	var joined api.JoinedTeam
	app.Stranger.Want(http.StatusOK, "POST", "/api/v1/invitation/accept", accept(token), &joined)
	if joined.TeamId != app.Owner.Team || people(t, app.Stranger)["stranger"] != "manager" {
		t.Errorf("joined %v as %q", joined.TeamId, people(t, app.Stranger)["stranger"])
	}
	app.Stranger.Want(http.StatusNotFound, "POST", "/api/v1/invitation/accept", accept(token), nil)
	app.Owner.Want(http.StatusConflict, "POST", "invitations", invite("STRANGER@example.com", "member"), nil)
	app.Owner.Want(http.StatusBadRequest, "POST", "invitations", invite("stranger", "member"), nil)
}

// The app of one company: strangers must not see the team that all colleagues share.
func TestInvitationIsNotForTheSharedTeam(t *testing.T) {
	t.Setenv("NEW_USERS", "shared-team")
	app := apptest.NewWith(t, apptest.Everything, teams.LoadConfig(config.NewEnv()))
	app.StartJobs()
	link, err := auth.CreateAdministrator(t.Context(), app.Database, "http://localhost", "boss@example.com")
	if err != nil {
		t.Fatal(err)
	}
	_, token, _ := strings.Cut(link, "#")
	boss := app.Visitor.Enter(useNew, body("token", token, "name", "Boss", "password", password)).InOwnTeam(app)
	enter := func(email string) (apptest.Person, api.Me) {
		person := app.Visitor.Enter("/api/v1/invitation/new-account", body("token", app.Mail.Wait(email, 1).Token(), "name", "New", "password", password))
		var me api.Me
		person.Want(http.StatusOK, "GET", "/api/v1/me", "", &me)
		return person, me
	}

	// Somebody who is invited to the shared team is in it, as every colleague. They make no other team.
	boss.Want(http.StatusNoContent, "POST", "invitations", invite("colleague@example.com", "manager"), nil)
	colleague, me := enter("colleague@example.com")
	if len(me.Teams) != 1 || me.Teams[0].Id != boss.Team || me.MayMakeTeam {
		t.Errorf("got %+v, want only the shared team", me)
	}
	colleague.Want(http.StatusForbidden, "POST", "/api/v1/teams", `{"name":"Side team"}`, nil)

	// An administrator makes another team, and invites a stranger to it.
	var side api.NewTeam
	boss.Want(http.StatusCreated, "POST", "/api/v1/teams", `{"name":"Side team"}`, &side)
	boss.Want(http.StatusNoContent, "POST", "/api/v1/teams/"+side.Id.String()+"/invitations", invite("outsider@example.com", "owner"), nil)
	outsider, me := enter("outsider@example.com")
	if len(me.Teams) != 1 || me.Teams[0].Id != side.Id || me.MayMakeTeam {
		t.Errorf("got %+v, want only the team of the invitation", me)
	}
	outsider.Want(http.StatusNotFound, "GET", "/api/v1/teams/"+boss.Team.String()+"/members", "", nil)
}

func TestInvitationLimits(t *testing.T) {
	app := apptest.New(t)
	stranger := app.Stranger.InOwnTeam(app)
	send := func(person apptest.Person, email string) int {
		return person.Send("POST", "invitations", invite(email, "member"), nil)
	}
	// Refused invitations do not count, not even for the person who sends them.
	for range 12 {
		if got := send(app.Member, "victim@example.com"); got != http.StatusForbidden {
			t.Fatalf("got status %d, want 403", got)
		}
		if got := send(app.Owner, "colleague@example.com"); got != http.StatusConflict {
			t.Fatalf("got status %d, want 409", got)
		}
	}
	if count := change(t, app, "SELECT * FROM attempts"); count != 0 {
		t.Errorf("got %d counts of refused invitations, want none", count)
	}
	for i := range 60 {
		want := http.StatusNoContent
		if i >= 5 {
			want = http.StatusTooManyRequests
		}
		if got := send(stranger, "victim@example.com"); got != want {
			t.Fatalf("invitation %d: got status %d, want %d", i+1, got, want)
		}
	}
	// The team, with more people who invite.
	for i := range 11 {
		person, want := app.Owner, http.StatusNoContent
		if i >= 5 {
			person = app.Manager
		}
		if i == 10 {
			change(t, app, "UPDATE team_members SET role = 'manager' WHERE user_id = $1 AND team_id = $2", app.Member.UserID, app.Owner.Team)
			person, want = app.Member, http.StatusTooManyRequests
		}
		if got := send(person, "victim@example.com"); got != want {
			t.Fatalf("invitation %d of the team: got status %d, want %d", i+1, got, want)
		}
	}
	// All teams together do not send endless email to one address.
	change(t, app, "DELETE FROM attempts WHERE count = 10")
	change(t, app, "UPDATE attempts SET count = 50 WHERE count = 15")
	if got := send(app.Member, "victim@example.com"); got != http.StatusTooManyRequests {
		t.Errorf("got status %d for the 51st invitation for an address, want 429", got)
	}
}

// The first letter of this address is the sign for degrees Kelvin. Postgres makes a normal k of it.
func TestAddressThatLooksTheSame(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	var people []uuid.UUID
	for name, email := range map[string]string{"kelvin": "\u212aim@example.com", "hidden": "k\x00im@example.com"} {
		person, err := db.InCore(t.Context(), app.Database, func(tx db.Tx) (users.Person, error) {
			id, err := users.SaveSignIn(t.Context(), tx, users.Identity{
				Issuer: "test", Subject: name, Email: email, EmailVerified: new(true), Name: "K\x00im", IsAdmin: false,
			}, teams.Welcome{})
			if err != nil {
				return users.Person{}, err
			}
			return users.Get(t.Context(), tx, id)
		})
		if err != nil || person.Name != "Kim" {
			t.Fatalf("%s: got %+v and error %v", name, person, err)
		}
		change(t, app, "INSERT INTO team_members VALUES ($1, $2, 'member', now())", app.Owner.Team, person.UserID)
		people = append(people, person.UserID)
	}
	app.Stranger.InOwnTeam(app).Want(http.StatusNoContent, "POST", "invitations", invite("kim@example.com", "owner"), nil)
	token := app.Mail.Wait("kim@example.com", 1).Token()
	for _, id := range people {
		_, err := db.InCore(t.Context(), app.Database, func(tx db.Tx) (uuid.UUID, error) { return members.Accept(t.Context(), tx, token, id) })
		var refused problem.Error
		if !errors.As(err, &refused) || refused.Code != "other_address" {
			t.Errorf("got error %v, want that the invitation is for another address", err)
		}
	}
	// The real Kim is not in the team yet, so the owner can invite them.
	app.Owner.Want(http.StatusNoContent, "POST", "invitations", invite("kim@example.com", "member"), nil)
}

func TestInvitationsThatStopWorking(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	sent := 0
	open := func(token string) int {
		return app.Stranger.Send("POST", "/api/v1/invitation/accept", accept(token), nil)
	}
	for name, stop := range map[string]func(){
		"withdrawn": func() {
			var list api.Invitations
			app.Colleague.Want(http.StatusForbidden, "GET", "invitations", "", nil)
			app.Manager.Want(http.StatusOK, "GET", "invitations", "", &list)
			if len(list.Invitations) != 1 || list.Invitations[0].Email != "stranger@example.com" || list.Invitations[0].InvitedBy != "manager" {
				t.Fatalf("got %+v", list)
			}
			app.Stranger.InOwnTeam(app).Want(http.StatusNotFound, "DELETE", "invitations/"+list.Invitations[0].Id.String(), "", nil)
			app.Manager.Want(http.StatusNoContent, "DELETE", "invitations/"+list.Invitations[0].Id.String(), "", nil)
		},
		"replaced": func() {
			app.Owner.Want(http.StatusNoContent, "POST", "invitations", invite("stranger@example.com", "member"), nil)
			sent++
			app.Mail.Wait("stranger@example.com", sent)
		},
		"too old": func() { change(t, app, "UPDATE invitations SET expires_at = now()") },
		"sender has less rights": func() {
			app.Owner.Want(http.StatusNoContent, "PUT", member(app.Manager), role("member"), nil)
			app.Owner.Want(http.StatusNoContent, "PUT", member(app.Manager), role("manager"), nil)
		},
		"sender was removed": func() {
			app.Owner.Want(http.StatusNoContent, "DELETE", member(app.Manager), "", nil)
			change(t, app, "INSERT INTO team_members VALUES ($1, $2, 'manager', now())", app.Owner.Team, app.Manager.UserID)
		},
	} {
		app.Manager.Want(http.StatusNoContent, "POST", "invitations", invite("stranger@example.com", "manager"), nil)
		sent++
		token := app.Mail.Wait("stranger@example.com", sent).Token()
		stop()
		if got := open(token); got != http.StatusNotFound {
			t.Errorf("%s: got status %d, want 404", name, got)
		}
		app.Visitor.Want(http.StatusNotFound, "POST", "/api/v1/invitation", accept(token), nil)
	}
}

func TestNobodyGivesMoreThanTheyHave(t *testing.T) {
	app := apptest.New(t)
	app.Manager.Want(http.StatusForbidden, "POST", "invitations", invite("new@example.com", "owner"), nil)
	app.Manager.Want(http.StatusForbidden, "PUT", member(app.Manager), role("owner"), nil)
	app.Manager.Want(http.StatusForbidden, "PUT", member(app.Member), role("owner"), nil)
	app.Manager.Want(http.StatusForbidden, "PUT", member(app.Owner), role("member"), nil)
	app.Manager.Want(http.StatusForbidden, "DELETE", member(app.Owner), "", nil)
	app.Member.Want(http.StatusForbidden, "DELETE", member(app.Colleague), "", nil)
	app.Manager.Want(http.StatusNotFound, "PUT", member(app.Stranger), role("member"), nil)
	app.Manager.Want(http.StatusNotFound, "DELETE", member(app.Stranger), "", nil)

	// The invitation of an owner for an owner is not for a manager to change either.
	app.Owner.Want(http.StatusNoContent, "POST", "invitations", invite("new@example.com", "owner"), nil)
	app.Manager.Want(http.StatusForbidden, "POST", "invitations", invite("new@example.com", "member"), nil)
	var list api.Invitations
	app.Manager.Want(http.StatusOK, "GET", "invitations", "", &list)
	if len(list.Invitations) != 1 || list.Invitations[0].MayChange || list.Invitations[0].Role != "owner" {
		t.Fatalf("got %+v", list)
	}
	app.Manager.Want(http.StatusForbidden, "DELETE", "invitations/"+list.Invitations[0].Id.String(), "", nil)

	app.Manager.Want(http.StatusNoContent, "PUT", member(app.Member), role("manager"), nil)
	app.Manager.Want(http.StatusNoContent, "DELETE", member(app.Colleague), "", nil)
	app.Colleague.Want(http.StatusNotFound, "GET", "members", "", nil)
	app.Member.Want(http.StatusNoContent, "DELETE", member(app.Member), "", nil)
	app.Member.Want(http.StatusNotFound, "GET", "members", "", nil)
	if got := fmt.Sprint(people(t, app.Owner)); got != "map[manager:manager owner:owner]" {
		t.Errorf("got %s", got)
	}
}

func TestTeam(t *testing.T) {
	app := apptest.New(t)
	app.Owner.Want(http.StatusNoContent, "PUT", "/api/v1/teams/"+app.Owner.Team.String(), `{"name":" The  best "}`, nil)
	app.Owner.Want(http.StatusBadRequest, "PUT", "/api/v1/teams/"+app.Owner.Team.String(), `{"name":"  "}`, nil)
	var me api.Me
	app.Member.Want(http.StatusOK, "GET", "/api/v1/me", "", &me)
	if len(me.Teams) != 2 || me.Teams[1].Name != "The best" {
		t.Errorf("got %+v", me.Teams)
	}

	var made api.NewTeam
	app.Member.Want(http.StatusCreated, "POST", "/api/v1/teams", `{"name":"Second"}`, &made)
	app.Owner.Want(http.StatusNotFound, "DELETE", "/api/v1/teams/"+made.Id.String(), "", nil)
	app.Member.Want(http.StatusNoContent, "DELETE", "/api/v1/teams/"+made.Id.String(), "", nil)
	change(t, app, "UPDATE teams SET is_shared = true WHERE id = $1", app.Owner.Team)
	app.Owner.Want(http.StatusConflict, "DELETE", "/api/v1/teams/"+app.Owner.Team.String(), "", nil)
	change(t, app, "UPDATE teams SET is_shared = false")
	app.Owner.Want(http.StatusNoContent, "DELETE", "/api/v1/teams/"+app.Owner.Team.String(), "", nil)
	app.Member.Want(http.StatusNotFound, "GET", "members", "", nil)
}

func TestTeamKeepsAnOwner(t *testing.T) {
	app := apptest.New(t)
	app.Owner.Want(http.StatusConflict, "DELETE", member(app.Owner), "", nil)
	app.Owner.Want(http.StatusConflict, "PUT", member(app.Owner), role("manager"), nil)

	// Two owners remove each other, take each other's role away, or both leave: at the same moment.
	for name, act := range map[string]func(self, other apptest.Person) int{
		"remove each other": func(self, other apptest.Person) int { return self.Send("DELETE", member(other), "", nil) },
		"demote each other": func(self, other apptest.Person) int { return self.Send("PUT", member(other), role("member"), nil) },
		"leave":             func(self, _ apptest.Person) int { return self.Send("DELETE", member(self), "", nil) },
		"demote themselves": func(self, _ apptest.Person) int { return self.Send("PUT", member(self), role("manager"), nil) },
		"without the app": func(self, _ apptest.Person) int {
			// Straight in the database, where only the trigger watches.
			_, err := db.InCore(context.Background(), app.Database, func(tx db.Tx) (int64, error) {
				tag, err := tx.Exec(context.Background(), "DELETE FROM team_members WHERE team_id = $1 AND user_id = $2", self.Team, self.UserID)
				return tag.RowsAffected(), err
			})
			if err != nil {
				return http.StatusConflict
			}
			return http.StatusNoContent
		},
	} {
		for range 10 {
			change(t, app, "DELETE FROM team_members WHERE team_id = $1 AND user_id = $2 AND role <> 'owner'", app.Owner.Team, app.Manager.UserID)
			change(t, app, `INSERT INTO team_members SELECT $1, id, 'owner', now() FROM users WHERE id = ANY ($2)
				ON CONFLICT (team_id, user_id) DO UPDATE SET role = 'owner'`, app.Owner.Team, []string{app.Owner.UserID.String(), app.Manager.UserID.String()})
			var both sync.WaitGroup
			var first, second int
			both.Go(func() { first = act(app.Owner, app.Manager) })
			both.Go(func() { second = act(app.Manager, app.Owner) })
			both.Wait()
			owners := 0
			for _, role := range people(t, app.Member) {
				if role == string(teams.RoleOwner) {
					owners++
				}
			}
			if owners != 1 || (first == http.StatusNoContent) == (second == http.StatusNoContent) {
				t.Fatalf("%s: got answers %d and %d, and %d owners, want one owner", name, first, second, owners)
			}
		}
	}
}

// A manager loses their role, and at the same moment helps somebody else up. Whoever is first,
// the manager does not do it after losing the role.
func TestRightsOfTheMomentCount(t *testing.T) {
	app := apptest.New(t)
	for range 20 {
		change(t, app, "UPDATE team_members SET role = 'manager' WHERE user_id = $1 AND team_id = $2", app.Manager.UserID, app.Owner.Team)
		change(t, app, "UPDATE team_members SET role = 'member' WHERE user_id = $1 AND team_id = $2", app.Member.UserID, app.Owner.Team)
		change(t, app, "DELETE FROM invitations")
		var all sync.WaitGroup
		var helped int
		all.Go(func() { app.Owner.Send("PUT", member(app.Manager), role("member"), nil) })
		all.Go(func() { app.Manager.Send("POST", "invitations", invite("friend@example.com", "manager"), nil) })
		all.Go(func() { helped = app.Manager.Send("PUT", member(app.Member), role("manager"), nil) })
		all.Wait()
		var list api.Invitations
		app.Owner.Want(http.StatusOK, "GET", "invitations", "", &list)
		if len(list.Invitations) != 0 {
			t.Fatal("the invitation of somebody who is no longer manager still works")
		}
		if roles := people(t, app.Owner); (roles["member"] == "manager") != (helped == http.StatusNoContent) {
			t.Fatalf("got answer %d and roles %v", helped, roles)
		}
	}
}

// The same, but with a manager who is certainly too late: the owner is still busy.
func TestChangesInATeamTakeTurns(t *testing.T) {
	app := apptest.New(t)
	answer := make(chan int, 1)
	_, err := db.InCore(t.Context(), app.Database, func(tx db.Tx) (int, error) {
		if err := teams.Lock(t.Context(), tx, app.Owner.Team); err != nil {
			return 0, err
		}
		if err := teams.SetRole(t.Context(), tx, app.Owner.Team, app.Manager.UserID, teams.RoleMember); err != nil {
			return 0, err
		}
		go func() { answer <- app.Manager.Send("POST", "invitations", invite("friend@example.com", "member"), nil) }()
		select {
		case early := <-answer:
			return 0, fmt.Errorf("the manager did not wait, and got answer %d", early)
		case <-time.After(300 * time.Millisecond):
			return 0, nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := <-answer; got != http.StatusForbidden {
		t.Errorf("got answer %d to somebody who is no longer manager, want 403", got)
	}
}

func TestAcceptingAtTheSameMoment(t *testing.T) {
	app := apptest.New(t)
	app.StartJobs()
	for i := range 10 {
		app.Owner.Want(http.StatusNoContent, "POST", "invitations", invite("stranger@example.com", "manager"), nil)
		token := app.Mail.Wait("stranger@example.com", i+1).Token()
		var list api.Invitations
		app.Owner.Want(http.StatusOK, "GET", "invitations", "", &list)
		var all sync.WaitGroup
		answers := make([]int, 3)
		for n := range 2 {
			all.Go(func() {
				answers[n] = app.Stranger.Send("POST", "/api/v1/invitation/accept", accept(token), nil)
			})
		}
		all.Go(func() {
			answers[2] = app.Owner.Send("DELETE", "invitations/"+list.Invitations[0].Id.String(), "", nil)
		})
		all.Wait()
		worked := 0
		for _, answer := range answers {
			if answer < 300 {
				worked++
			}
		}
		_, joined := people(t, app.Owner)["stranger"]
		if worked != 1 || joined == (answers[2] == http.StatusNoContent) {
			t.Fatalf("got answers %v, joined %v: want that only one of the three works", answers, joined)
		}
		change(t, app, "DELETE FROM team_members WHERE team_id = $1 AND user_id = $2", app.Owner.Team, app.Stranger.UserID)
		change(t, app, "DELETE FROM attempts")
	}
}
