// Package limits counts how often somebody tries something. The counts are in the database, so
// they are the same for every copy of the app and stay after a restart.
package limits

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"time"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/problem"
	"example.com/myapp/internal/core/secret"
)

// Limit is how often the same person, address or account may do one thing.
type Limit struct {
	Name string
	Max  int32
	Per  time.Duration
}

// Count counts one attempt, and returns a problem.Error when it is one too many. It counts
// before the attempt and in a transaction of its own: many attempts at the same moment, or
// attempts that fail, count too.
func (l Limit) Count(ctx context.Context, database *db.Database, who string) error {
	now := db.Now()
	counted, err := db.InCore(ctx, database, func(tx db.Tx) (queries.CountAttemptRow, error) {
		return queries.New(tx).CountAttempt(ctx, queries.CountAttemptParams{Key: l.key(who), ResetsAt: now.Add(l.Per), Now: now})
	})
	if err != nil {
		return fmt.Errorf("count attempt: %w", err)
	}
	if counted.Count <= l.Max {
		return nil
	}
	wait := counted.ResetsAt.Sub(now)
	return problem.Error{
		Status: http.StatusTooManyRequests, Code: "too_many_attempts", Wait: wait,
		Title: "Too many attempts. Try again in " + minutes(wait) + ".",
	}
}

// Forget starts counting again, because it was the right person after all.
func (l Limit) Forget(ctx context.Context, tx db.Tx, who string) error {
	return queries.New(tx).ForgetAttempts(ctx, l.key(who))
}

// Clean removes what no longer counts.
func Clean(ctx context.Context, tx db.Tx) error {
	return queries.New(tx).DeleteOldAttempts(ctx, db.Now())
}

func (l Limit) key(who string) []byte { return secret.Hash(l.Name + "\n" + who) }

func minutes(wait time.Duration) string {
	if n := int(math.Ceil(wait.Round(time.Second).Minutes())); n > 1 {
		return fmt.Sprintf("%d minutes", n)
	}
	return "a minute"
}
