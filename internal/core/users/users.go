// Package users knows who uses the app, and tells who sent a request.
package users

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/teams"
)

// Actor is the person on whose behalf something happens.
type Actor struct {
	UserID  uuid.UUID
	Email   string
	Name    string
	isAdmin bool // only sign-in decides this
}

func (a Actor) IsAdmin() bool { return a.isAdmin }

type actorKey struct{}

// WithActor returns a context that belongs to a signed-in user.
func WithActor(ctx context.Context, actor Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, actor)
}

// ActorFrom returns the signed-in user, if there is one.
func ActorFrom(ctx context.Context) (Actor, bool) {
	actor, ok := ctx.Value(actorKey{}).(Actor)
	return actor, ok
}

// Current returns the signed-in user in a handler. It must not be used in public operations.
func Current(ctx context.Context) Actor {
	actor, ok := ActorFrom(ctx)
	if !ok {
		panic("users.Current used in a public operation")
	}
	return actor
}

// Identity is what a sign-in tells about a person.
type Identity struct {
	Issuer  string
	Subject string
	Email   string
	Name    string
	IsAdmin bool
}

// SaveSignIn creates or updates the user. Admin rights always follow the
// identity, so they are also removed here. A new user gets a team.
func SaveSignIn(ctx context.Context, tx db.Tx, identity Identity, welcome teams.Welcome) (Actor, error) {
	newID := db.NewID()
	user, err := queries.New(tx).UpsertUser(ctx, queries.UpsertUserParams{
		ID: newID, Issuer: identity.Issuer, Subject: identity.Subject,
		Email: identity.Email, Name: identity.Name, IsAdmin: identity.IsAdmin, Now: db.Now(),
	})
	if err != nil {
		return Actor{}, fmt.Errorf("save user: %w", err)
	}
	if user.ID == newID {
		err = welcome.NewUser(ctx, tx, user.ID, user.Name)
	}
	return FromRow(user), err
}

// Get returns a user. In the transaction of a team, it finds only people in that team.
func Get(ctx context.Context, tx db.Tx, id uuid.UUID) (Actor, error) {
	user, err := queries.New(tx).GetUser(ctx, id)
	return FromRow(user), db.Found(err, "get user")
}

// Find accepts a user ID or an email address. An email address must match exactly one user.
func Find(ctx context.Context, tx db.Tx, idOrEmail string) (Actor, error) {
	if id, err := uuid.Parse(idOrEmail); err == nil {
		return Get(ctx, tx, id)
	}
	found, err := queries.New(tx).FindUsersByEmail(ctx, idOrEmail)
	if err != nil {
		return Actor{}, fmt.Errorf("find user: %w", err)
	}
	switch len(found) {
	case 0:
		return Actor{}, db.ErrNotFound
	case 1:
		return FromRow(found[0]), nil
	}
	return Actor{}, fmt.Errorf("%d users have this email address: use a user ID", len(found))
}

// FromRow is for the other packages of core: features cannot make such a row.
func FromRow(user queries.User) Actor {
	return Actor{UserID: user.ID, Email: user.Email, Name: user.Name, isAdmin: user.IsAdmin}
}
