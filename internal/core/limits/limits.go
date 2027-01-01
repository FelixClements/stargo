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

// Limit is how often the same person, address or account may do one thing, or how much of it.
type Limit struct {
	Name string
	Max  int32
	Per  time.Duration
}

// Attempt is one attempt of somebody, for one limit.
type Attempt struct {
	limit Limit
	who   string
	times int32
}

// By says who does it: a person, an address, or several of these with a line break in between.
func (l Limit) By(who string) Attempt { return Attempt{limit: l, who: who, times: 1} }

// Times lets an attempt count for more than one, such as the megabytes of a file.
func (a Attempt) Times(n int32) Attempt {
	a.times = n
	return a
}

// Count counts an attempt for all its limits, or returns a problem.Error when one of them is
// reached. Then it counts for none of them. Otherwise, somebody who is refused could go on until
// the limit of an account is reached too, and lock out its owner. Give all limits of an attempt
// together, the narrowest first.
//
// Call it before the attempt. It has a transaction of its own, so attempts that fail count too.
func Count(ctx context.Context, database *db.Database, attempts ...Attempt) error {
	return db.DoInCore(ctx, database, func(tx db.Tx) error { return CountIn(ctx, tx, attempts...) })
}

// CountIn is Count for something that counts only when it succeeds. The transaction must end
// with the error that this returns.
func CountIn(ctx context.Context, tx db.Tx, attempts ...Attempt) error {
	now := db.Now()
	for _, attempt := range attempts {
		counted, err := queries.New(tx).CountAttempt(ctx, queries.CountAttemptParams{Key: attempt.key(), Times: attempt.times, ResetsAt: now.Add(attempt.limit.Per), Now: now})
		if err != nil {
			return fmt.Errorf("count attempt: %w", err)
		}
		if counted.Count > attempt.limit.Max {
			wait := counted.ResetsAt.Sub(now)
			return problem.Error{
				Status: http.StatusTooManyRequests, Code: "too_many_attempts", Wait: wait,
				Title: "Too many attempts. Try again in " + minutes(wait) + ".",
			}
		}
	}
	return nil
}

// Forget starts counting again, because it was the right person after all.
func Forget(ctx context.Context, tx db.Tx, attempts ...Attempt) error {
	for _, attempt := range attempts {
		if err := queries.New(tx).ForgetAttempts(ctx, attempt.key()); err != nil {
			return fmt.Errorf("forget attempts: %w", err)
		}
	}
	return nil
}

// TakeBack takes back one attempt that succeeded. Earlier ones go on counting, because somebody
// with an account of their own could otherwise sign in between guesses to start again.
func TakeBack(ctx context.Context, tx db.Tx, attempts ...Attempt) error {
	for _, attempt := range attempts {
		if err := queries.New(tx).TakeBackAttempt(ctx, attempt.key()); err != nil {
			return fmt.Errorf("take back attempt: %w", err)
		}
	}
	return nil
}

// Clean removes what no longer counts.
func Clean(ctx context.Context, tx db.Tx) error {
	return queries.New(tx).DeleteOldAttempts(ctx, db.Now())
}

func (a Attempt) key() []byte { return secret.Hash(a.limit.Name + "\n" + a.who) }

func minutes(wait time.Duration) string {
	switch n := int(math.Ceil(wait.Round(time.Second).Minutes())); {
	case n > 120:
		return fmt.Sprintf("%d hours", int(math.Ceil(float64(n)/60)))
	case n > 1:
		return fmt.Sprintf("%d minutes", n)
	}
	return "a minute"
}
