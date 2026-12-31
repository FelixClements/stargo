package auth

import (
	"context"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/jobs"
	"example.com/myapp/internal/core/limits"
	"example.com/myapp/internal/core/members"
)

// cleanup deletes every hour what no longer works: sessions, links, invitations and counts.
type cleanup struct{}

func (cleanup) Kind() string { return "sign_in_cleanup" }

func init() {
	jobs.RegisterCore(cleanUp)
	jobs.Schedule(river.PeriodicInterval(time.Hour), cleanup{})
}

func cleanUp(ctx context.Context, deps jobs.Deps, _ cleanup) error {
	count, err := db.InCore(ctx, deps.Database, func(tx db.Tx) (int64, error) {
		if err := queries.New(tx).DeleteExpiredEmailLinks(ctx, db.Now()); err != nil {
			return 0, err
		}
		if err := queries.New(tx).DeleteExpiredWaitingIdentities(ctx, db.Now()); err != nil {
			return 0, err
		}
		if err := queries.New(tx).DeleteOldNotices(ctx, db.Now().Add(-30*24*time.Hour)); err != nil {
			return 0, err
		}
		if err := members.Clean(ctx, tx); err != nil {
			return 0, err
		}
		if err := limits.Clean(ctx, tx); err != nil {
			return 0, err
		}
		return deleteExpiredSessions(ctx, tx)
	})
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "deleted expired sessions", "count", count)
	return nil
}
