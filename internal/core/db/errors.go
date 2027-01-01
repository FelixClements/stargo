package db

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"example.com/myapp/internal/core/problem"
)

// ErrNotFound means that the record does not exist, or that this user may not know that it does.
var ErrNotFound = problem.New(http.StatusNotFound, "not_found", "Not found")

// VersionConflictError means that someone else changed the record first.
type VersionConflictError struct{ Current int32 }

func (e VersionConflictError) Error() string {
	return fmt.Sprintf("the record was changed in the meantime and now has version %d", e.Current)
}

// Found turns "no rows" of a query for one record into ErrNotFound, and explains other errors.
func Found(err error, doing string) error { return FoundOr(err, doing, ErrNotFound) }

// FoundOr is Found with another error for a record that is not there.
func FoundOr(err error, doing string, missing error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, ErrNotFound):
		return missing
	}
	return fmt.Errorf("%s: %w", doing, err)
}

// Violates tells whether Postgres refused a change because of this constraint or trigger.
func Violates(err error, constraint string) bool {
	var refused *pgconn.PgError
	return errors.As(err, &refused) && refused.ConstraintName == constraint
}

// Now returns the time with the precision that the database keeps.
func Now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }

// NewID returns an ID that sorts by creation time.
func NewID() uuid.UUID { return uuid.Must(uuid.NewV7()) }

// Changed turns "no rows" of a query that changes one record into ErrNotFound, and explains other errors.
func Changed(count int64, err error, doing string) error {
	if err == nil && count == 0 {
		err = ErrNotFound
	}
	return Found(err, doing)
}
