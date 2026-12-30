package store

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"example.com/myapp/internal/store/gen"
)

// Identity is what a sign-in tells about a person.
type Identity struct {
	Issuer  string
	Subject string
	Email   string
	Name    string
	IsAdmin bool
}

// SaveSignIn creates or updates the user. Admin rights always follow the
// identity, so they are also removed here.
func (s *Store) SaveSignIn(ctx context.Context, identity Identity) (Actor, error) {
	user, err := s.q.UpsertUser(ctx, gen.UpsertUserParams{
		ID: newID(), Issuer: identity.Issuer, Subject: identity.Subject,
		Email: identity.Email, Name: identity.Name, IsAdmin: identity.IsAdmin, Now: now(),
	})
	if err != nil {
		return Actor{}, fmt.Errorf("save user: %w", err)
	}
	return actor(user), nil
}

// GetUser returns the user for whom a job works.
func (s *Store) GetUser(ctx context.Context, id uuid.UUID) (Actor, error) {
	user, err := s.q.GetUser(ctx, id)
	if isNoRows(err) {
		return Actor{}, ErrNotFound
	}
	if err != nil {
		return Actor{}, fmt.Errorf("get user: %w", err)
	}
	return actor(user), nil
}

// FindUser accepts a user ID or an email address. An email address must match exactly one user.
func (s *Store) FindUser(ctx context.Context, idOrEmail string) (Actor, error) {
	if id, err := uuid.Parse(idOrEmail); err == nil {
		return s.GetUser(ctx, id)
	}
	users, err := s.q.FindUsersByEmail(ctx, idOrEmail)
	if err != nil {
		return Actor{}, fmt.Errorf("find user: %w", err)
	}
	switch len(users) {
	case 0:
		return Actor{}, ErrNotFound
	case 1:
		return actor(users[0]), nil
	}
	return Actor{}, fmt.Errorf("%d users have this email address: use a user ID", len(users))
}

func actor(user gen.User) Actor {
	return Actor{UserID: user.ID, Email: user.Email, Name: user.Name, IsAdmin: user.IsAdmin}
}
