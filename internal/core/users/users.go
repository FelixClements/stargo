// Package users knows who uses the app, and tells who sent a request.
package users

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/teams"
)

// Person is somebody who uses the app.
type Person struct {
	UserID uuid.UUID
	Email  string
	Name   string
}

// Actor is the person on whose behalf something happens.
type Actor struct {
	Person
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

// Identity is what the provider of single sign-on tells about a person. The issuer and the
// subject identify the account there. Nothing here is joined because of an equal email address.
type Identity struct {
	Issuer        string
	Subject       string
	Email         string
	EmailVerified *bool // nil when the provider does not tell
	Name          string
	IsAdmin       bool
}

// SaveSignIn creates or updates the user of an identity. Admin rights of the provider always
// follow the identity, so they are also removed here. A new user gets a team.
func SaveSignIn(ctx context.Context, tx db.Tx, identity Identity, welcome teams.Welcome) (Actor, error) {
	// Two sign-ins of a new person at the same moment take turns.
	if err := Lock(ctx, tx, identity.Issuer+"\n"+identity.Subject); err != nil {
		return Actor{}, err
	}
	// An address in another form than the app uses never matches anything. This looks at what the
	// provider really sent, because without its hidden signs it can be the address of somebody else.
	var address *string
	if clean, err := CleanEmail(identity.Email); err == nil {
		address = &clean
	}
	identity.Email, identity.Name = withoutControls(identity.Email), withoutControls(identity.Name)
	q := queries.New(tx)
	userID, err := q.UpdateIdentity(ctx, queries.UpdateIdentityParams{
		Issuer: identity.Issuer, Subject: identity.Subject,
		Email: address, EmailVerified: identity.EmailVerified, IsAdmin: identity.IsAdmin,
	})
	switch err := db.Found(err, "update identity"); {
	case errors.Is(err, db.ErrNotFound):
		if userID, err = Create(ctx, tx, identity.Email, identity.Name); err != nil {
			return Actor{}, err
		}
		err := q.CreateIdentity(ctx, queries.CreateIdentityParams{
			Issuer: identity.Issuer, Subject: identity.Subject, UserID: userID,
			Email: address, EmailVerified: identity.EmailVerified, IsAdmin: identity.IsAdmin,
		})
		if err != nil {
			return Actor{}, fmt.Errorf("create identity: %w", err)
		}
		if err := welcome.NewUser(ctx, tx, userID, identity.Name); err != nil {
			return Actor{}, err
		}
	case err != nil:
		return Actor{}, err
	default:
		err := q.UpdateUserFromIdentity(ctx, queries.UpdateUserFromIdentityParams{ID: userID, Email: identity.Email, Name: identity.Name, Now: db.Now()})
		if err != nil {
			return Actor{}, fmt.Errorf("update user: %w", err)
		}
	}
	return FindActor(ctx, tx, userID)
}

// Create saves a new user, who cannot sign in yet and is in no team.
func Create(ctx context.Context, tx db.Tx, email, name string) (uuid.UUID, error) {
	id := db.NewID()
	if err := queries.New(tx).CreateUser(ctx, queries.CreateUserParams{ID: id, Email: email, Name: name, Now: db.Now()}); err != nil {
		return uuid.Nil, fmt.Errorf("create user: %w", err)
	}
	return id, nil
}

// Lock lets transactions about the same thing take turns, also when there is no record of it yet.
func Lock(ctx context.Context, tx db.Tx, about string) error {
	if err := queries.New(tx).LockText(ctx, about); err != nil {
		return fmt.Errorf("lock: %w", err)
	}
	return nil
}

// FindActor returns a user with their rights in the app. Only signing in uses it.
func FindActor(ctx context.Context, tx db.Tx, id uuid.UUID) (Actor, error) {
	person, err := Get(ctx, tx, id)
	if err != nil {
		return Actor{}, err
	}
	isAdmin, err := queries.New(tx).IsAdministrator(ctx, id)
	if err != nil {
		return Actor{}, fmt.Errorf("get rights: %w", err)
	}
	return Actor{Person: person, isAdmin: isAdmin}, nil
}

// MakeAdministrator gives somebody the rights of an administrator of the app.
func MakeAdministrator(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	if err := queries.New(tx).AddAdministrator(ctx, queries.AddAdministratorParams{UserID: id, Now: db.Now()}); err != nil {
		return fmt.Errorf("add administrator: %w", err)
	}
	return nil
}

// WithAddress returns the users to whom an address of CleanEmail belongs. The provider of single
// sign-on may leave out whether it checked the address.
func WithAddress(ctx context.Context, tx db.Tx, email string) ([]uuid.UUID, error) {
	return withAddress(ctx, tx, email, false)
}

func withAddress(ctx context.Context, tx db.Tx, email string, surely bool) ([]uuid.UUID, error) {
	found, err := queries.New(tx).UsersWithAddress(ctx, queries.UsersWithAddressParams{Email: email, Surely: surely})
	if err != nil {
		return nil, fmt.Errorf("find users with address: %w", err)
	}
	return found, nil
}

// Get returns a user. In the transaction of a team, it finds only people in that team.
func Get(ctx context.Context, tx db.Tx, id uuid.UUID) (Person, error) {
	user, err := queries.New(tx).GetUser(ctx, id)
	return fromRow(user), db.Found(err, "get user")
}

// Find accepts a user ID or an email address. An email address must match exactly one user.
func Find(ctx context.Context, tx db.Tx, idOrEmail string) (Person, error) {
	if id, err := uuid.Parse(idOrEmail); err == nil {
		return Get(ctx, tx, id)
	}
	email, _ := CleanEmail(idOrEmail) // empty finds nobody
	found, err := queries.New(tx).FindUsersByEmail(ctx, queries.FindUsersByEmailParams{Typed: idOrEmail, Email: email})
	if err != nil {
		return Person{}, fmt.Errorf("find user: %w", err)
	}
	switch len(found) {
	case 0:
		return Person{}, db.ErrNotFound
	case 1:
		return fromRow(found[0]), nil
	}
	ids := make([]string, len(found))
	for i, user := range found {
		ids[i] = user.ID.String()
	}
	return Person{}, fmt.Errorf("several users have this email address, so use a user ID: %s", strings.Join(ids, ", "))
}

// FindForRights is Find for giving somebody more rights. An address is enough only when it is
// certain that it belongs to this user: anybody can type the address of somebody else at some providers.
func FindForRights(ctx context.Context, tx db.Tx, idOrEmail string) (Person, error) {
	user, err := Find(ctx, tx, idOrEmail)
	if _, notID := uuid.Parse(idOrEmail); err != nil || notID == nil {
		return user, err
	}
	email, _ := CleanEmail(idOrEmail)
	sure, err := withAddress(ctx, tx, email, true)
	if err == nil && !slices.Contains(sure, user.UserID) {
		err = fmt.Errorf("the sign-in service does not say that it checked this address. If you are sure that %s (%s) is the right person, use this instead of the address: %s", user.Name, user.Email, user.UserID)
	}
	return user, err
}

func fromRow(user queries.User) Person {
	return Person{UserID: user.ID, Email: user.Email, Name: user.Name}
}
