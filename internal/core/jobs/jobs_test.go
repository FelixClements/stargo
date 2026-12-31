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
)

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
	queue, err := New(Deps{Database: database, Mail: mail.New(mail.Config{}), PublicURL: ""})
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

func TestArgumentsAreOnlyIDs(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("a job can store an email address")
		}
	}()
	Register(report[leakyJob])
}
