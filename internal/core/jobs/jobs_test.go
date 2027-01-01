package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/mail"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/testdb"
	"example.com/myapp/internal/core/users"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type testJob struct {
	Number int `json:"number"`
}

func (testJob) Kind() string { return "test_job" }

type everyTeamJob struct{}

func (everyTeamJob) Kind() string { return "test_every_team" }

type leakyJob struct {
	Email string `json:"email"`
}

func (leakyJob) Kind() string { return "test_leaky" }

// done receives the team that a job worked for, as Postgres sees it.
var done = make(chan ran, 100)

type ran struct {
	kind string
	team uuid.UUID
}

func report[T river.JobArgs](ctx context.Context, job Job, args T) error {
	_, err := db.InTx(ctx, job.Team, func(tx db.Tx) (struct{}, error) {
		var team uuid.UUID
		err := tx.QueryRow(ctx, "SELECT id FROM teams").Scan(&team)
		done <- ran{args.Kind(), team}
		return struct{}{}, err
	})
	return err
}

func init() {
	Register(report[testJob])
	Register(report[everyTeamJob])
	EveryTeam(river.PeriodicInterval(time.Hour), everyTeamJob{})
}

func TestJobsWorkForTheirTeam(t *testing.T) {
	database := testdb.New(t)
	teamOf := map[uuid.UUID]bool{}
	var members []db.Team
	for _, name := range []string{"a", "b"} {
		user := testdb.NewUser(t, database, name, false).UserID
		id, err := db.InCore(t.Context(), database, func(tx db.Tx) (uuid.UUID, error) {
			own, err := teams.OfUser(t.Context(), tx, user)
			if err != nil || len(own) != 1 {
				t.Fatalf("got teams %v and error %v, want one", own, err)
			}
			return own[0].ID, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		teamOf[id] = true
		members = append(members, database.Team(id, user))
	}
	queue, err := New(Deps{Database: database, Mail: mail.New(mail.Config{}, ""), PublicURL: ""})
	if err != nil {
		t.Fatal(err)
	}
	for _, member := range members {
		_, err := db.InTx(t.Context(), member, func(tx db.Tx) (struct{}, error) {
			return struct{}{}, queue.Enqueue(t.Context(), tx, testJob{Number: 1})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err = db.InCore(t.Context(), database, func(tx db.Tx) (struct{}, error) {
		if err := queue.Enqueue(t.Context(), tx, testJob{Number: 2}); err == nil {
			t.Error("a transaction without a team can add a job")
		}
		// As if somebody adds it around Enqueue.
		raw, _, _ := tx.ForJobs()
		_, err := queue.client.InsertTx(t.Context(), raw, testJob{Number: 3}, nil)
		return struct{}{}, err
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := queue.Start(context.WithoutCancel(t.Context())); err != nil {
		t.Fatal(err)
	}
	seen := map[ran]int{}
	for range 4 {
		select {
		case job := <-done:
			seen[job]++
		case <-time.After(20 * time.Second):
			t.Fatalf("only these jobs ran: %v", seen)
		}
	}
	if err := queue.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	for team := range teamOf {
		for _, kind := range []string{"test_job", "test_every_team"} {
			if seen[ran{kind, team}] != 1 {
				t.Errorf("%s ran %d times for team %s, want once", kind, seen[ran{kind, team}], team)
			}
		}
	}
	if len(done) > 0 {
		t.Errorf("a job without a team ran: %v", <-done)
	}
}

// Somebody leaves the team, or is blocked, while a job that they caused waits.
func TestJobOfSomebodyWhoLeft(t *testing.T) {
	database := testdb.New(t)
	owner, member := testdb.NewUser(t, database, "owner", false).UserID, testdb.NewUser(t, database, "member", false).UserID
	blocked := testdb.NewUser(t, database, "blocked", false).UserID
	queue, err := New(Deps{Database: database, Mail: mail.New(mail.Config{}, ""), PublicURL: ""})
	if err != nil {
		t.Fatal(err)
	}
	inCore := func(fn func(tx db.Tx) (uuid.UUID, error)) uuid.UUID {
		t.Helper()
		id, err := db.InCore(t.Context(), database, fn)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	team := inCore(func(tx db.Tx) (uuid.UUID, error) {
		id, err := teams.Create(t.Context(), tx, "team", owner)
		if err != nil {
			return id, err
		}
		if err := teams.Add(t.Context(), tx, id, blocked, teams.RoleMember); err != nil {
			return id, err
		}
		return id, teams.Add(t.Context(), tx, id, member, teams.RoleMember)
	})
	add := func(user uuid.UUID, number int) {
		_, err := db.InTx(t.Context(), database.Team(team, user), func(tx db.Tx) (struct{}, error) {
			return struct{}{}, queue.Enqueue(t.Context(), tx, testJob{Number: number})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	add(member, 1)
	add(owner, 2)
	add(blocked, 3)
	inCore(func(tx db.Tx) (uuid.UUID, error) { return team, teams.Remove(t.Context(), tx, team, member) })
	inCore(func(tx db.Tx) (uuid.UUID, error) { return team, users.Block(t.Context(), tx, blocked) })
	if err := queue.Start(context.WithoutCancel(t.Context())); err != nil {
		t.Fatal(err)
	}
	states := map[string]int{}
	for range 200 {
		inCore(func(tx db.Tx) (uuid.UUID, error) {
			clear(states)
			var cancelled, completed int
			err := tx.QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE state = 'cancelled'), count(*) FILTER (WHERE state = 'completed')
				FROM river_job WHERE kind = 'test_job'`).Scan(&cancelled, &completed)
			states["cancelled"], states["completed"] = cancelled, completed
			return team, err
		})
		if states["cancelled"]+states["completed"] == 3 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := queue.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if states["cancelled"] != 2 || states["completed"] != 1 {
		t.Errorf("got %v, want only the job of the owner to run", states)
	}
	for len(done) > 0 {
		<-done
	}
}

func TestArgumentsAreOnlyIDs(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("a job can store an email address")
		}
	}()
	Register(report[leakyJob])
}
