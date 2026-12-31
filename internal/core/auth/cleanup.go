package auth

import (
	"context"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/jobs"
)

// sessionCleanup deletes expired sessions every hour. It is also the example of a scheduled job.
type sessionCleanup struct{}

func (sessionCleanup) Kind() string { return "session_cleanup" }

type sessionCleanupWorker struct {
	river.WorkerDefaults[sessionCleanup]
	database *db.Database
}

func init() {
	jobs.Register(func(workers *river.Workers, deps jobs.Deps) {
		river.AddWorker(workers, &sessionCleanupWorker{database: deps.Database})
	})
	jobs.Schedule(river.PeriodicInterval(time.Hour), sessionCleanup{})
}

func (w *sessionCleanupWorker) Work(ctx context.Context, _ *river.Job[sessionCleanup]) error {
	count, err := db.InTx(ctx, w.database, func(tx db.Tx) (int64, error) { return deleteExpiredSessions(ctx, tx) })
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "deleted expired sessions", "count", count)
	return nil
}
