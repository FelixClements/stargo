// Package jobs runs work in the background. Jobs are stored in the app's own
// database and are retried when they fail.
//
// To add a job, write a file jobs.go with the arguments, the worker
// and a call to Register. Add a call to Schedule unless another action starts it.
package jobs

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/mail"
)

// Deps is what workers may use.
type Deps struct {
	Database  *db.Database
	Mail      *mail.Mailer
	PublicURL string
}

var (
	registrations []func(*river.Workers, Deps)
	scheduled     []*river.PeriodicJob
)

// Register adds a worker. Call it from an init function in the file of the job.
func Register(add func(*river.Workers, Deps)) { registrations = append(registrations, add) }

// Schedule runs a job repeatedly. Only one running copy of the app adds it each time.
func Schedule(schedule river.PeriodicSchedule, args river.JobArgs) {
	scheduled = append(scheduled, river.NewPeriodicJob(schedule,
		func() (river.JobArgs, *river.InsertOpts) { return args, nil }, &river.PeriodicJobOpts{RunOnStart: true}))
}

type Queue struct{ client *river.Client[pgx.Tx] }

func New(deps Deps) (*Queue, error) {
	workers := river.NewWorkers()
	for _, add := range registrations {
		add(workers, deps)
	}
	client, err := river.NewClient(deps.Database.JobDriver(), &river.Config{
		Workers:      workers,
		Queues:       map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 10}},
		PeriodicJobs: scheduled,
		Logger:       slog.Default(),
		// Rebuilding indexes needs the owner role, which the running app does not have.
		ReindexerSchedule: river.NeverSchedule(),
	})
	if err != nil {
		return nil, fmt.Errorf("set up job queue: %w", err)
	}
	return &Queue{client}, nil
}

// Enqueue adds a job in the transaction of tx. The job runs only if the transaction is saved.
func (q *Queue) Enqueue(ctx context.Context, tx db.Tx, args river.JobArgs) error {
	if _, err := q.client.InsertTx(ctx, tx.ForJobs(), args, nil); err != nil {
		return fmt.Errorf("add job %s: %w", args.Kind(), err)
	}
	return nil
}

func (q *Queue) Start(ctx context.Context) error { return q.client.Start(ctx) }

// Stop waits until running jobs are done, or until ctx ends.
func (q *Queue) Stop(ctx context.Context) error { return q.client.Stop(ctx) }
