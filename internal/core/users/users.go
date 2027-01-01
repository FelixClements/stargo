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
	ways    Ways
}

func (a Actor) IsAdmin() bool { return a.isAdmin }

// StillAdmin looks again, in the transaction that needs these rights. First use LockAccounts or
// Hold, so that a sign-in that takes them away at this moment is either over or waits.
func (a Actor) StillAdmin(ctx context.Context, tx db.Tx) (bool, error) {
	rights, err := RightsOf(ctx, tx, a.UserID, a.ways)
	return rights != Rights{}, err
}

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

// comparable returns the address in the form that the app uses, or nil when it cannot have that
// form. Such an address never matches anything. This looks at what the provider really sent, because
// without its hidden signs it can be the address of somebody else.
func (identity Identity) comparable() *string {
	clean, err := CleanEmail(identity.Email)
	if err != nil {
		return nil
	}
	return &clean
}

// SaveSignIn creates or updates the user of an identity. A new user gets a team.
func SaveSignIn(ctx context.Context, tx db.Tx, identity Identity, welcome teams.Welcome) (uuid.UUID, error) {
	userID, err := UpdateIdentity(ctx, tx, identity)
	if !errors.Is(err, db.ErrNotFound) {
		return userID, err
	}
	name, address := withoutControls(identity.Name), identity.comparable()
	if userID, err = Create(ctx, tx, withoutControls(identity.Email), name, WithSSO); err != nil {
		return uuid.Nil, err
	}
	err = queries.New(tx).CreateIdentity(ctx, queries.CreateIdentityParams{
		Issuer: identity.Issuer, Subject: identity.Subject, UserID: userID,
		Email: address, EmailVerified: identity.EmailVerified, IsAdmin: identity.IsAdmin,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("create identity: %w", err)
	}
	return userID, welcome.NewUser(ctx, tx, userID, name)
}

// UpdateIdentity saves what the provider says now about somebody who was here before, and returns
// who that is. Admin rights of the provider always follow it, so they are also removed here. For
// somebody new, it is ErrNotFound.
func UpdateIdentity(ctx context.Context, tx db.Tx, identity Identity) (uuid.UUID, error) {
	// It can take the rights of an administrator away, and so takes turns with what those do.
	if err := LockAccounts(ctx, tx); err != nil {
		return uuid.Nil, err
	}
	// Two sign-ins of a new person at the same moment take turns.
	if err := Lock(ctx, tx, identity.Issuer+"\n"+identity.Subject); err != nil {
		return uuid.Nil, err
	}
	q, address := queries.New(tx), identity.comparable()
	known, err := q.GetOwnerOfIdentity(ctx, queries.GetOwnerOfIdentityParams{Issuer: identity.Issuer, Subject: identity.Subject})
	if err := db.Found(err, "find identity"); err != nil {
		return uuid.Nil, err
	}
	if address != nil && (known.Email == nil || *known.Email != *address) {
		if err := TakeAddress(ctx, tx, *address, WithSSO); err != nil {
			return uuid.Nil, err
		}
	}
	if err := HoldForChange(ctx, tx, known.UserID); err != nil {
		return uuid.Nil, err
	}
	err = q.UpdateIdentity(ctx, queries.UpdateIdentityParams{
		UserID: known.UserID, Email: address, EmailVerified: identity.EmailVerified, IsAdmin: identity.IsAdmin,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("update identity: %w", err)
	}
	err = q.UpdateUserFromIdentity(ctx, queries.UpdateUserFromIdentityParams{
		ID: known.UserID, Email: withoutControls(identity.Email), Name: withoutControls(identity.Name), Now: db.Now(),
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("update user: %w", err)
	}
	return known.UserID, nil
}

// Create saves a new user, who cannot sign in yet and is in no team.
func Create(ctx context.Context, tx db.Tx, email, name, way string) (uuid.UUID, error) {
	if address, err := CleanEmail(email); err == nil {
		if err := TakeAddress(ctx, tx, address, way); err != nil {
			return uuid.Nil, err
		}
	}
	id := db.NewID()
	if err := queries.New(tx).CreateUser(ctx, queries.CreateUserParams{ID: id, Email: email, Name: name, SignsInWith: way, Now: db.Now()}); err != nil {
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
func FindActor(ctx context.Context, tx db.Tx, id uuid.UUID, ways Ways) (Actor, error) {
	person, err := Get(ctx, tx, id)
	if err != nil {
		return Actor{}, err
	}
	rights, err := RightsOf(ctx, tx, id, ways)
	return Actor{Person: person, isAdmin: rights != Rights{}, ways: ways}, err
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
