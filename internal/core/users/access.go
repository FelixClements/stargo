package users

import (
	"context"
	"errors"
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

// Block keeps somebody out from now on. Use auth.Block, which also ends what is still open. It locks
// the address too, so nobody can make an account with it at this moment.
func Block(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	address, err := AddressOf(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := Lock(ctx, tx, address); err != nil {
		return err
	}
	if err := HoldForChange(ctx, tx, id); err != nil && !errors.Is(err, ErrBlocked) {
		return err
	}
	if now, err := AddressOf(ctx, tx, id); err != nil {
		return err
	} else if now != address {
		return problem.New(http.StatusConflict, "changed", "The address of this person changed at this moment. Try again.")
	}
	_, err = queries.New(tx).BlockUser(ctx, queries.BlockUserParams{ID: id, Now: new(db.Now())})
	return db.Found(err, "block user")
}

func Unblock(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	_, err := queries.New(tx).UnblockUser(ctx, id)
	return db.Found(err, "unblock user")
}

// Ways tells how people can sign in to this app now. What a provider said that the app does not use
// any more, counts for nothing.
type Ways struct {
	Password   bool
	Issuer     string // of single sign-on, or empty
	AdminBySSO bool   // the provider decides who is administrator
}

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

// RemoveAdministrator takes away the rights that the app gave and those of single sign-on. The last
// ones come back when the provider still says so at the next sign-in. Use auth.RemoveAdministrator,
// which makes that sign-in necessary.
func RemoveAdministrator(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	if err := HoldForChange(ctx, tx, id); err != nil && !errors.Is(err, ErrBlocked) {
		return err
	}
	q := queries.New(tx)
	if err := errors.Join(q.RemoveAdministrator(ctx, id), q.ForgetAdminBySSO(ctx, id)); err != nil {
		return fmt.Errorf("remove administrator: %w", err)
	}
	return nil
}

// Rights tells who gave somebody the rights of an administrator.
type Rights struct{ OfApp, OfSSO bool }

func RightsOf(ctx context.Context, tx db.Tx, id uuid.UUID, ways Ways) (Rights, error) {
	rights, err := queries.New(tx).GetRights(ctx, queries.GetRightsParams{UserID: id, AdminBySso: ways.AdminBySSO, Issuer: ways.Issuer})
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
	rights, err := RightsOf(ctx, tx, id, ways)
	if err != nil || rights == (Rights{}) {
		return err
	}
	others, err := queries.New(tx).HasOtherAdministrator(ctx, queries.HasOtherAdministratorParams{
		UserID: id, OnlyOfApp: rights.OfApp, ByPassword: ways.Password, Issuer: ways.Issuer, AdminBySso: ways.AdminBySSO,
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

// AddressOf returns the address with which this account counts for others: the one of the password, or
// the one of the provider when it can be compared.
func AddressOf(ctx context.Context, tx db.Tx, id uuid.UUID) (string, error) {
	address, err := queries.New(tx).GetAddressOf(ctx, id)
	if err != nil {
		return "", fmt.Errorf("get address of user: %w", err)
	}
	return address, nil
}

// How somebody signs in.
const (
	WithPassword = "password"
	WithSSO      = "sso"
)

var (
	// ErrHasAccount is the answer to somebody who showed that this address is theirs.
	ErrHasAccount = problem.New(http.StatusConflict, "has_account",
		"This address already has an account. Sign in with that one, or choose a new password if you forgot it.")
	errAddressBlocked = problem.New(http.StatusForbidden, "account_blocked",
		"This address belongs to an account that is blocked. Ask the people who run this app.")
)

// UseOfAddress tells whether somebody signs in with an address and a password, whether that account is
// blocked, and whether any account with this address is.
type UseOfAddress struct{ HasPassword, IsPasswordBlocked, IsBlocked bool }

func FindUseOfAddress(ctx context.Context, tx db.Tx, address string) (UseOfAddress, error) {
	use, err := queries.New(tx).GetUseOfAddress(ctx, address)
	if err != nil {
		return UseOfAddress{}, fmt.Errorf("find use of address: %w", err)
	}
	return UseOfAddress(use), nil
}

// TakeAddress decides who may have an address, and lets others who want the same one wait for this
// transaction. Whoever gets an address calls this: a new account, another address, and single sign-on.
func TakeAddress(ctx context.Context, tx db.Tx, address, way string) error {
	if err := Lock(ctx, tx, address); err != nil {
		return err
	}
	use, err := FindUseOfAddress(ctx, tx, address)
	switch {
	case err != nil:
		return err
	case use.IsBlocked:
		return errAddressBlocked
	case use.HasPassword && way == WithPassword:
		return ErrHasAccount
	}
	return nil
}

// OwnsAddress tells whether the address of a user is really theirs. The provider must say so when surely is true.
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
