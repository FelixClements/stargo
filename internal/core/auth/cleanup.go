package auth

import (
	"context"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/jobs"
)

// sessionCleanup deletes expired sessions every hour.
type sessionCleanup struct{}

func (sessionCleanup) Kind() string { return "session_cleanup" }

func init() {
	jobs.RegisterCore(river.PeriodicInterval(time.Hour), sessionCleanup{}, cleanUpSessions)
}

func cleanUpSessions(ctx context.Context, database *db.Database, _ sessionCleanup) error {
	count, err := db.InCore(ctx, database, func(tx db.Tx) (int64, error) { return deleteExpiredSessions(ctx, tx) })
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "deleted expired sessions", "count", count)
	return nil
}
