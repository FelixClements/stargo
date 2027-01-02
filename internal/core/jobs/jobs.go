// Package jobs runs work in the background. Jobs are stored in the app's own
// database and are retried when they fail. A job works for one team, just as a request.
//
// To add a job, write a file jobs.go in the folder of the feature, with the arguments and the work:
//
//	type itemCreated struct {
//		ItemID uuid.UUID `json:"item_id"`
//	}
//
//	func (itemCreated) Kind() string { return "item_created" }
//
//	func init() { jobs.Register(sendItemCreated) }
//
//	func sendItemCreated(ctx context.Context, job jobs.Job, args itemCreated) error {
//
// An action adds it with Queue.Enqueue. To run it at fixed times for each team, add
// jobs.EveryTeam(river.PeriodicInterval(24*time.Hour), itemReminder{}) to init. It then also runs
// each time the app starts. Any job can run twice, so that must do no harm. A job does not run
// when the person who caused it is no longer in the team.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"example.com/myapp/internal/core/alerts"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/files"
	"example.com/myapp/internal/core/mail"
	"example.com/myapp/internal/core/teams"
)

// Deps is what jobs use.
type Deps struct {
	Database  *db.Database
	Mail      *mail.Mailer
	Files     *files.Store
	PublicURL string
	Alerts    *alerts.Alerts
}

// Job is what the work of a feature receives.
type Job struct {
	Team      db.Team
	TeamID    uuid.UUID
	UserID    uuid.UUID // who caused the job, or uuid.Nil for a job at a fixed time
	Mail      *mail.Mailer
	PublicURL string
}

var (
	registrations []func(*river.Workers, Deps)
	scheduled     []*river.PeriodicJob
	everyTeam     = map[string]river.JobArgs{}
	ofCore        = map[string]bool{}
)

// for whom a job works. It is stored with the job, outside its arguments.
type owner struct {
	TeamID uuid.UUID `json:"team_id"`
	UserID uuid.UUID `json:"user_id"`
}

type worker[T river.JobArgs] struct {
	river.WorkerDefaults[T]
	work func(context.Context, *river.Job[T]) error
}

func (w *worker[T]) Work(ctx context.Context, job *river.Job[T]) error { return w.work(ctx, job) }

// Register adds a job of a feature. Call it from an init function in the file of the job.
func Register[T river.JobArgs](work func(ctx context.Context, job Job, args T) error) {
	checkArguments[T]()
	registrations = append(registrations, func(workers *river.Workers, deps Deps) {
		river.AddWorker(workers, &worker[T]{work: func(ctx context.Context, job *river.Job[T]) error {
			var of owner
			if err := json.Unmarshal(job.Metadata, &of); err != nil || of.TeamID == uuid.Nil {
				return river.JobCancel(errors.New("this job has no team"))
			}
			if of.UserID != uuid.Nil {
				if _, err := teams.Find(ctx, deps.Database, of.TeamID, of.UserID); errors.Is(err, db.ErrNotFound) {
					return river.JobCancel(errors.New("the person who caused this job is no longer in the team"))
				} else if err != nil {
					return err
				}
			}
			return work(ctx, Job{
				Team: deps.Database.Team(of.TeamID, of.UserID), TeamID: of.TeamID, UserID: of.UserID,
				Mail: deps.Mail, PublicURL: deps.PublicURL,
			}, job.Args)
		}})
	})
}

// RegisterCore adds a job of core itself, which works outside the teams.
func RegisterCore[T river.JobArgs](work func(ctx context.Context, deps Deps, args T) error) {
	checkArguments[T]()
	var args T
	ofCore[args.Kind()] = true
	registrations = append(registrations, func(workers *river.Workers, deps Deps) {
		river.AddWorker(workers, &worker[T]{work: func(ctx context.Context, job *river.Job[T]) error {
			return work(ctx, deps, job.Args)
		}})
	})
}

func init() { RegisterCore(addForEveryTeam) }

// EveryTeam runs a job of a feature at fixed times, once for each team.
func EveryTeam(when river.PeriodicSchedule, args river.JobArgs) {
	everyTeam[args.Kind()] = args
	Schedule(when, forEveryTeam{Job: jobKind(args.Kind())})
}

// Schedule runs a job of core at fixed times, and when the app starts. Only one running copy of
// the app adds it each time.
func Schedule(when river.PeriodicSchedule, args river.JobArgs) {
	scheduled = append(scheduled, river.NewPeriodicJob(when,
		func() (river.JobArgs, *river.InsertOpts) { return args, nil }, &river.PeriodicJobOpts{RunOnStart: true}))
}

type jobKind string

// forEveryTeam adds one job for each team.
type forEveryTeam struct {
	Job jobKind `json:"job"`
}

func (forEveryTeam) Kind() string { return "for_every_team" }

func addForEveryTeam(ctx context.Context, deps Deps, args forEveryTeam) error {
	job, known := everyTeam[string(args.Job)]
	if !known {
		return nil // an earlier version of the app had this job
	}
	return db.DoInCore(ctx, deps.Database, func(tx db.Tx) error {
		ids, err := teams.IDs(ctx, tx)
		if err != nil {
			return err
		}
		client := river.ClientFromContext[pgx.Tx](ctx)
		raw, _, _ := tx.ForJobs()
		for _, id := range ids {
			if err := insert(ctx, client, raw, job, owner{TeamID: id, UserID: uuid.Nil}); err != nil {
				return err
			}
		}
		return nil
	})
}

// checkArguments stops the app at the start when a job stores more than it may. Arguments stay
// in the database after the job, so they are only IDs, numbers and times: the job looks up the rest.
func checkArguments[T river.JobArgs]() {
	allowed := map[reflect.Type]bool{
		reflect.TypeFor[uuid.UUID](): true, reflect.TypeFor[time.Time](): true, reflect.TypeFor[bool](): true,
		reflect.TypeFor[int](): true, reflect.TypeFor[int32](): true, reflect.TypeFor[int64](): true, reflect.TypeFor[jobKind](): true,
	}
	args := reflect.TypeFor[T]()
	if args.Kind() != reflect.Struct {
		panic(fmt.Sprintf("job %s: the arguments must be a struct", args))
	}
	for field := range args.Fields() {
		if !allowed[field.Type] {
			panic(fmt.Sprintf("job %s: %s cannot be in the arguments of a job, only IDs, numbers and times: look up the rest in the job", args, field.Name))
		}
	}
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
		ErrorHandler: failures{deps.Alerts},
		Logger:       slog.Default(),
		// Rebuilding indexes needs the owner role, which the running app does not have.
		ReindexerSchedule: river.NeverSchedule(),
	})
	if err != nil {
		return nil, fmt.Errorf("set up job queue: %w", err)
	}
	return &Queue{client}, nil
}

// failures tells about a job that fails for about four hours, and about one that fails for the last
// time, after three weeks. Something that is away for a moment is no news.
type failures struct{ alerts *alerts.Alerts }

func (f failures) HandleError(_ context.Context, job *rivertype.JobRow, _ error) *river.ErrorHandlerResult {
	if isNews(job) {
		f.alerts.JobFailed(job.Kind, job.Attempt, job.Attempt == job.MaxAttempts)
	}
	return nil
}

func isNews(job *rivertype.JobRow) bool { return job.Attempt == 10 || job.Attempt == job.MaxAttempts }

func (f failures) HandlePanic(ctx context.Context, job *rivertype.JobRow, _ any, _ string) *river.ErrorHandlerResult {
	return f.HandleError(ctx, job, nil)
}

// Enqueue adds a job in the transaction of tx, for the same team. The job runs only if the
// transaction is saved. In a transaction of core, only a job of core has no team.
func (q *Queue) Enqueue(ctx context.Context, tx db.Tx, args river.JobArgs) error {
	raw, team, user := tx.ForJobs()
	if (team == uuid.Nil) != ofCore[args.Kind()] {
		return fmt.Errorf("add job %s: a job of a feature needs the transaction of a team, and one of core that of core", args.Kind())
	}
	return insert(ctx, q.client, raw, args, owner{TeamID: team, UserID: user})
}

func insert(ctx context.Context, client *river.Client[pgx.Tx], raw pgx.Tx, args river.JobArgs, of owner) error {
	metadata, err := json.Marshal(of)
	if err != nil {
		return err
	}
	if _, err := client.InsertTx(ctx, raw, args, &river.InsertOpts{Metadata: metadata}); err != nil {
		return fmt.Errorf("add job %s: %w", args.Kind(), err)
	}
	return nil
}

func (q *Queue) Start(ctx context.Context) error { return q.client.Start(ctx) }

// Stop waits until running jobs are done, or until ctx ends.
func (q *Queue) Stop(ctx context.Context) error { return q.client.Stop(ctx) }
