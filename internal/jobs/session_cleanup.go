package jobs

import (
	"context"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"example.com/myapp/internal/store"
)

// SessionCleanup deletes expired sessions every hour. It is also the example of a scheduled job.
type SessionCleanup struct{}

func (SessionCleanup) Kind() string { return "session_cleanup" }

type sessionCleanupWorker struct {
	river.WorkerDefaults[SessionCleanup]
	store *store.Store
}

func init() {
	register(func(workers *river.Workers, deps Deps) {
		river.AddWorker(workers, &sessionCleanupWorker{store: deps.Store})
	})
	schedule(river.PeriodicInterval(time.Hour), SessionCleanup{})
}

func (w *sessionCleanupWorker) Work(ctx context.Context, _ *river.Job[SessionCleanup]) error {
	count, err := w.store.DeleteExpiredSessions(ctx)
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "deleted expired sessions", "count", count)
	return nil
}
