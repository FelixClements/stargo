package users

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/problem"
)

// This file decides who may still come in, and who is administrator.
//
// Things that happen at the same moment take turns with locks. Every transaction of core takes
// them in this order, so that two never wait for each other. It skips those that it does not need:
//
//  1. LockAccounts, for changes to accounts and administrators
//  2. Lock, for an email address or an account of single sign-on
//  3. Hold or HoldForChange, for the person
//  4. teams.Lock, for several teams in the order of their IDs
//  5. passwords, links, invitations and sessions
//  6. the counts of the package limits

// ErrBlocked is the answer to somebody who may not come in any more. Only somebody who showed who
// they are gets it.
var ErrBlocked = problem.New(http.StatusForbidden, "account_blocked", "This account is blocked. Ask the people who run this app.")

// LockAccounts lets all changes to accounts and administrators take turns.
func LockAccounts(ctx context.Context, tx db.Tx) error { return Lock(ctx, tx, "accounts") }

// Hold refuses somebody who is blocked, and lets a block that comes now wait for this
// transaction. Whatever somebody does for themselves outside the data of a team starts with it.
func Hold(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	isBlocked, err := queries.New(tx).HoldUser(ctx, id)
	return refuseBlocked(isBlocked, err)
}

// HoldForChange is Hold for changing the account itself. Only one transaction at a time gets it.
func HoldForChange(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	isBlocked, err := queries.New(tx).HoldUserForChange(ctx, id)
	return refuseBlocked(isBlocked, err)
}

func refuseBlocked(isBlocked bool, err error) error {
	if err == nil && isBlocked {
		return ErrBlocked
	}
	return db.Found(err, "hold user")
}

// Block keeps somebody out from now on. Use auth.Block, which also ends what is still open.
func Block(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	_, err := queries.New(tx).BlockUser(ctx, queries.BlockUserParams{ID: id, Now: new(db.Now())})
	return db.Found(err, "block user")
}

func Unblock(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	_, err := queries.New(tx).UnblockUser(ctx, id)
	return db.Found(err, "unblock user")
}

// Ways tells how people can sign in to this app now.
type Ways struct{ Password, SSO bool }

// MakeAdministrator gives somebody the rights of an administrator of the app.
func MakeAdministrator(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	if err := HoldForChange(ctx, tx, id); err != nil {
		return err
	}
	if err := queries.New(tx).AddAdministrator(ctx, queries.AddAdministratorParams{UserID: id, Now: db.Now()}); err != nil {
		return fmt.Errorf("add administrator: %w", err)
	}
	return nil
}

// RemoveAdministrator takes the rights away that the app itself gave.
func RemoveAdministrator(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	if err := queries.New(tx).RemoveAdministrator(ctx, id); err != nil {
		return fmt.Errorf("remove administrator: %w", err)
	}
	return nil
}

// Rights tells who gave somebody the rights of an administrator.
type Rights struct{ OfApp, OfSSO bool }

func RightsOf(ctx context.Context, tx db.Tx, id uuid.UUID) (Rights, error) {
	rights, err := queries.New(tx).GetRights(ctx, id)
	if err != nil {
		return Rights{}, fmt.Errorf("get rights: %w", err)
	}
	return Rights{OfApp: rights.OfApp, OfSSO: rights.OfSso}, nil
}

// KeepAdministrator refuses to let the last administrator who can sign in go. Call it before
// somebody gives up their own rights or account, after LockAccounts.
//
// Rights of single sign-on can be gone at the next sign-in. So they do not count when somebody goes
// who has the rights of the app itself. When nobody has those, they do.
func KeepAdministrator(ctx context.Context, tx db.Tx, id uuid.UUID, ways Ways) error {
	rights, err := RightsOf(ctx, tx, id)
	if err != nil || rights == (Rights{}) {
		return err
	}
	others, err := queries.New(tx).HasOtherAdministrator(ctx, queries.HasOtherAdministratorParams{
		UserID: id, OnlyOfApp: rights.OfApp, ByPassword: ways.Password, BySso: ways.SSO,
	})
	if err != nil {
		return fmt.Errorf("count administrators: %w", err)
	}
	if !others {
		return problem.New(http.StatusConflict, "last_administrator",
			"You are the last administrator. First make somebody else administrator on the page Users. Rights that come from single sign-on do not count, because they can be gone tomorrow.")
	}
	return nil
}

// ErrIdentityTaken is about an account of single sign-on. It never moves to another user.
var ErrIdentityTaken = problem.New(http.StatusConflict, "sso_taken",
	"This account of single sign-on already belongs to another account in this app. To connect it here, first delete that other account.")

// OwnerOfIdentity returns whose account of single sign-on this is, or ErrNotFound.
func OwnerOfIdentity(ctx context.Context, tx db.Tx, issuer, subject string) (uuid.UUID, error) {
	id, err := queries.New(tx).GetOwnerOfIdentity(ctx, queries.GetOwnerOfIdentityParams{Issuer: issuer, Subject: subject})
	return id, db.Found(err, "find identity")
}

// Connect lets somebody also sign in with an account of single sign-on. Both must be proven.
func Connect(ctx context.Context, tx db.Tx, identity queries.CreateIdentityParams) error {
	count, err := queries.New(tx).CreateIdentity(ctx, identity)
	if err == nil && count == 0 {
		return ErrIdentityTaken
	}
	if err != nil {
		return fmt.Errorf("connect identity: %w", err)
	}
	return nil
}

// Disconnect removes every account of single sign-on of this user.
func Disconnect(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	if err := queries.New(tx).DeleteIdentities(ctx, id); err != nil {
		return fmt.Errorf("disconnect identities: %w", err)
	}
	return nil
}

// HasIdentity tells whether somebody can come in through this provider.
func HasIdentity(ctx context.Context, tx db.Tx, id uuid.UUID, issuer string) (bool, error) {
	has, err := queries.New(tx).HasIdentity(ctx, queries.HasIdentityParams{UserID: id, Issuer: issuer})
	if err != nil {
		return false, fmt.Errorf("find identity of user: %w", err)
	}
	return has, nil
}

// OwnsAddress tells whether an address belongs to a user. The provider must say so when surely is true.
func OwnsAddress(ctx context.Context, tx db.Tx, user Person, surely bool) (bool, error) {
	email, _ := CleanEmail(user.Email) // empty belongs to nobody
	owners, err := withAddress(ctx, tx, email, surely)
	return slices.Contains(owners, user.UserID), err
}

// Rename and SetAddress are only for somebody with a password. For others, the provider decides.
func Rename(ctx context.Context, tx db.Tx, id uuid.UUID, name string) error {
	if err := queries.New(tx).RenameUser(ctx, queries.RenameUserParams{ID: id, Name: name, Now: db.Now()}); err != nil {
		return fmt.Errorf("rename user: %w", err)
	}
	return nil
}

func SetAddress(ctx context.Context, tx db.Tx, id uuid.UUID, email string) error {
	if err := queries.New(tx).SetUserEmail(ctx, queries.SetUserEmailParams{ID: id, Email: email, Now: db.Now()}); err != nil {
		return fmt.Errorf("change address of user: %w", err)
	}
	return nil
}

// Delete removes a user with their ways to sign in. What they made for a team stays, without an
// author. First use teams.LeaveAll.
func Delete(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	if err := queries.New(tx).DeleteUser(ctx, id); err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	return nil
}
