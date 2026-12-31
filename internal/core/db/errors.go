package db

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrNotFound means that the record does not exist, or that this user may not know that it does.
var ErrNotFound = errors.New("not found")

// VersionConflictError means that someone else changed the record first.
type VersionConflictError struct{ Current int32 }

func (e VersionConflictError) Error() string {
	return fmt.Sprintf("the record was changed in the meantime and now has version %d", e.Current)
}

// Found turns "no rows" of a query for one record into ErrNotFound, and explains other errors.
func Found(err error, doing string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNotFound
	}
	return fmt.Errorf("%s: %w", doing, err)
}

// Now returns the time with the precision that the database keeps.
func Now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }

// NewID returns an ID that sorts by creation time.
func NewID() uuid.UUID { return uuid.Must(uuid.NewV7()) }
