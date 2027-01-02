package app

import (
	"context"
	"time"

	"github.com/riverqueue/river"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/history"
	"example.com/myapp/internal/core/jobs"
)

// cleanup removes every day the content of files that are gone, and history that is too old.
type cleanup struct{}

func (cleanup) Kind() string { return "data_cleanup" }

func init() {
	jobs.RegisterCore(cleanUp)
	jobs.Schedule(river.PeriodicInterval(24*time.Hour), cleanup{})
}

func cleanUp(ctx context.Context, deps jobs.Deps, _ cleanup) error {
	err := db.DoInCore(ctx, deps.Database, func(tx db.Tx) error { return history.Forget(ctx, tx) })
	if err != nil {
		return err
	}
	return deps.Files.Clean(ctx)
}
