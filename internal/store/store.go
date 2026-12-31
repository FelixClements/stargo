// Package store is the only code that talks to the database. It returns plain
// Go types and decides which records a user may reach.
//
// Each table has one owning feature. Only that feature's file changes the table;
// other features call its functions.
package store

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/store/gen"
)

// Actor is the person on whose behalf something happens.
type Actor struct {
	UserID  uuid.UUID
	Email   string
	Name    string
	isAdmin bool // only sign-in decides this
}

func (a Actor) IsAdmin() bool { return a.isAdmin }

// Admin proves that an administrator asked. Functions that reach the records of
// every user receive it. Only AsAdmin makes a valid one.
type Admin struct{ actor Actor }

// AsAdmin returns ErrNotAdmin for everyone else.
func (a Actor) AsAdmin() (Admin, error) {
	if !a.isAdmin {
		return Admin{}, ErrNotAdmin
	}
	return Admin{a}, nil
}

// Check returns ErrNotAdmin unless AsAdmin made this value.
func (a Admin) Check() error {
	if !a.actor.isAdmin {
		return ErrNotAdmin
	}
	return nil
}

// ErrNotAdmin means that only administrators may do this.
var ErrNotAdmin = errors.New("not an administrator")

// ErrNotFound means that the record does not exist, or that this user may not know that it does.
var ErrNotFound = errors.New("not found")

// VersionConflictError means that someone else changed the record first.
type VersionConflictError struct{ Current int32 }

func (e VersionConflictError) Error() string {
	return fmt.Sprintf("the record was changed in the meantime and now has version %d", e.Current)
}

// Store gives access to the database, inside or outside a transaction.
type Store struct {
	conn connection
	q    *gen.Queries
}

// now returns the time with the precision that the database keeps.
func now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }

// newID returns an ID that sorts by creation time.
func newID() uuid.UUID { return uuid.Must(uuid.NewV7()) }
