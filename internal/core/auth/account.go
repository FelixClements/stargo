package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/limits"
	"example.com/myapp/internal/core/members"
	"example.com/myapp/internal/core/problem"
	"example.com/myapp/internal/core/secret"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/users"
	"example.com/myapp/internal/gen/api"
)

var errNoPassword = problem.New(http.StatusConflict, "no_password", "This account signs in with single sign-on. The sign-in service decides about the name, the address and the password.")

// change runs fn for an account that the person who asks may change now: they showed not long ago
// who they are, and their session still works. All such changes take turns.
//
// An address that the account gets is locked here already, because of the order of the locks that
// internal/core/users/access.go describes.
func (a *Auth) change(ctx context.Context, fn func(tx db.Tx, userID uuid.UUID) error, addresses ...string) error {
	id := users.Current(ctx).UserID
	return db.DoInCore(ctx, a.database, func(tx db.Tx) error {
		if err := users.LockAccounts(ctx, tx); err != nil {
			return err
		}
		for _, address := range addresses {
			if err := users.Lock(ctx, tx, address); err != nil {
				return err
			}
		}
		if err := users.HoldForChange(ctx, tx, id); err != nil {
			return err
		}
		if err := a.checkProof(ctx, tx); err != nil {
			return err
		}
		return fn(tx, id)
	})
}

// checkProof looks at the session as it is now. A new password or a block may just have ended it.
func (a *Auth) checkProof(ctx context.Context, tx db.Tx) error {
	session, err := findSession(ctx, tx, visitorOf(ctx).session)
	if err == nil && !isProven(session) {
		return errProveFirst
	}
	return db.FoundOr(err, "check proof", errSessionGone)
}

// passwordOf refuses an account of single sign-on.
func passwordOf(ctx context.Context, tx db.Tx, userID uuid.UUID) (queries.GetPasswordOfRow, error) {
	password, err := queries.New(tx).GetPasswordOf(ctx, userID)
	return password, db.FoundOr(err, "get password of user", errNoPassword)
}

func (a *Auth) AccountApiGet(ctx context.Context, _ api.AccountApiGetRequestObject) (api.AccountApiGetResponseObject, error) {
	user, current, now := users.Current(ctx), secret.Hash(visitorOf(ctx).session), db.Now()
	return db.InCore(ctx, a.database, func(tx db.Tx) (api.AccountApiGet200JSONResponse, error) {
		answer := api.AccountApiGet200JSONResponse{
			Name: user.Name, Email: user.Email, HasPassword: false, IsProven: false, Teams: nil, Sessions: []api.Session{},
		}
		_, err := passwordOf(ctx, tx, user.UserID)
		if err != nil && !errors.Is(err, errNoPassword) {
			return answer, err
		}
		answer.HasPassword = err == nil
		if answer.Teams, err = accountTeams(ctx, tx, user.UserID); err != nil {
			return answer, err
		}
		sessions, err := queries.New(tx).ListSessions(ctx, queries.ListSessionsParams{UserID: user.UserID, Now: now, UsedAfter: now.Add(-unusedLifetime)})
		if err != nil {
			return answer, fmt.Errorf("list sessions: %w", err)
		}
		for _, session := range sessions {
			isCurrent := string(session.TokenHash) == string(current)
			answer.IsProven = answer.IsProven || isCurrent && isProven(session)
			answer.Sessions = append(answer.Sessions, api.Session{
				Id: session.ID, Device: session.Device, CreatedAt: session.CreatedAt, SeenAt: session.SeenAt, IsCurrent: isCurrent,
			})
		}
		return answer, nil
	})
}

func accountTeams(ctx context.Context, tx db.Tx, userID uuid.UUID) ([]api.AccountTeam, error) {
	own, err := teams.OfUser(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	answer := make([]api.AccountTeam, len(own))
	for i, team := range own {
		answer[i] = api.AccountTeam{Id: team.ID, Name: team.Name, Role: api.Role(team.Role), AfterDeletion: team.AfterDeletion()}
	}
	return answer, nil
}

func (a *Auth) AccountApiRename(ctx context.Context, request api.AccountApiRenameRequestObject) (api.AccountApiRenameResponseObject, error) {
	name, err := users.CleanName(request.Body.Name)
	if err != nil {
		return nil, err
	}
	id := users.Current(ctx).UserID
	return api.AccountApiRename204Response{}, db.DoInCore(ctx, a.database, func(tx db.Tx) error {
		if err := users.HoldForChange(ctx, tx, id); err != nil {
			return err
		}
		if _, err := passwordOf(ctx, tx, id); err != nil {
			return err
		}
		return users.Rename(ctx, tx, id, name)
	})
}

func (a *Auth) AccountApiProveWithPassword(ctx context.Context, request api.AccountApiProveWithPasswordRequestObject) (api.AccountApiProveWithPasswordResponseObject, error) {
	id := users.Current(ctx).UserID
	own, err := db.InCore(ctx, a.database, func(tx db.Tx) (queries.GetPasswordOfRow, error) { return passwordOf(ctx, tx, id) })
	if err != nil {
		return nil, err
	}
	_, err = withPassword(ctx, a, own.Email, request.Body.Password, func(tx db.Tx, userID uuid.UUID) (struct{}, error) {
		if userID != id {
			return struct{}{}, errWrongPassword // the address went to somebody else in the meantime
		}
		return struct{}{}, prove(ctx, tx, userID, visitorOf(ctx).session, db.Now())
	})
	if errors.Is(err, errWrongPassword) {
		err = problem.New(http.StatusForbidden, "wrong_password", "The password is not right.")
	}
	return api.AccountApiProveWithPassword204Response{}, err
}

// prove remembers in a session that this person showed who they are.
func prove(ctx context.Context, tx db.Tx, userID uuid.UUID, session string, at time.Time) error {
	count, err := queries.New(tx).ProveSession(ctx, queries.ProveSessionParams{TokenHash: secret.Hash(session), UserID: userID, ProvenAt: at})
	if err != nil {
		return fmt.Errorf("prove session: %w", err)
	}
	if count == 0 {
		return errSessionGone
	}
	return nil
}

func (a *Auth) AccountApiChangePassword(ctx context.Context, request api.AccountApiChangePasswordRequestObject) (api.AccountApiChangePasswordResponseObject, error) {
	// First without the slow work, for somebody who may not do this at all or does it too often.
	err := a.change(ctx, func(tx db.Tx, userID uuid.UUID) error {
		if _, err := passwordOf(ctx, tx, userID); err != nil {
			return err
		}
		return limits.CountIn(ctx, tx, changesOfUser.By(aboutPassword+"\n"+userID.String()))
	})
	if err != nil {
		return nil, err
	}
	hash, err := hashPassword(ctx, request.Body.Password)
	if err != nil {
		return nil, err
	}
	return api.AccountApiChangePassword204Response{}, a.change(ctx, func(tx db.Tx, userID uuid.UUID) error {
		if err := a.notify(ctx, tx, userID, aboutPassword); err != nil {
			return err
		}
		q := queries.New(tx)
		if err := q.DeleteEmailLinksOf(ctx, &userID); err != nil {
			return fmt.Errorf("delete links of user: %w", err)
		}
		if err := a.endOtherSessions(ctx, tx, userID); err != nil {
			return err
		}
		return q.SetPassword(ctx, queries.SetPasswordParams{UserID: userID, Hash: hash, Now: db.Now()})
	})
}

func (a *Auth) endOtherSessions(ctx context.Context, tx db.Tx, userID uuid.UUID) error {
	_, err := queries.New(tx).DeleteUserSessions(ctx, queries.DeleteUserSessionsParams{UserID: userID, Except: secret.Hash(visitorOf(ctx).session)})
	return err
}

func (a *Auth) AccountApiEndOtherSessions(ctx context.Context, _ api.AccountApiEndOtherSessionsRequestObject) (api.AccountApiEndOtherSessionsResponseObject, error) {
	return api.AccountApiEndOtherSessions204Response{}, db.DoInCore(ctx, a.database, func(tx db.Tx) error {
		return a.endOtherSessions(ctx, tx, users.Current(ctx).UserID)
	})
}

func (a *Auth) AccountApiEndSession(ctx context.Context, request api.AccountApiEndSessionRequestObject) (api.AccountApiEndSessionResponseObject, error) {
	return api.AccountApiEndSession204Response{}, db.DoInCore(ctx, a.database, func(tx db.Tx) error {
		count, err := queries.New(tx).DeleteSessionByID(ctx, queries.DeleteSessionByIDParams{ID: request.Id, UserID: users.Current(ctx).UserID})
		if err == nil && count == 0 {
			err = db.ErrNotFound
		}
		return err
	})
}

func (a *Auth) AccountApiDelete(ctx context.Context, request api.AccountApiDeleteRequestObject) (api.AccountApiDeleteResponseObject, error) {
	err := a.change(ctx, func(tx db.Tx, userID uuid.UUID) error {
		if err := users.KeepAdministrator(ctx, tx, userID, a.ways()); err != nil {
			return err
		}
		if err := a.notify(ctx, tx, userID, aboutDeletion); err != nil {
			return err
		}
		if err := teams.LeaveAll(ctx, tx, userID, request.Body.Teams); err != nil {
			return err
		}
		if err := forgetAddress(ctx, tx, userID); err != nil {
			return err
		}
		return users.Delete(ctx, tx, userID)
	})
	if err != nil {
		return nil, err
	}
	slog.InfoContext(ctx, "deleted an account", "user_id", users.Current(ctx).UserID)
	return api.AccountApiDelete204Response{Headers: api.AccountApiDelete204ResponseHeaders{SetCookie: a.cookie("session", "", -1).String()}}, nil
}

// forgetAddress ends the invitations for the address of an account that no longer uses it, unless
// somebody else has the same one.
func forgetAddress(ctx context.Context, tx db.Tx, userID uuid.UUID) error {
	address, err := users.AddressOf(ctx, tx, userID)
	if err != nil {
		return err
	}
	owners, err := users.WithAddress(ctx, tx, address)
	if err != nil || !slices.Equal(owners, []uuid.UUID{userID}) {
		return err
	}
	return members.ForgetAddress(ctx, tx, address)
}

// AccountApiChangeAddress does the same for every address. Only the job looks who has it.
func (a *Auth) AccountApiChangeAddress(ctx context.Context, request api.AccountApiChangeAddressRequestObject) (api.AccountApiChangeAddressResponseObject, error) {
	email, err := users.CleanEmail(request.Body.Email)
	if err != nil {
		return nil, err
	}
	return api.AccountApiChangeAddress204Response{}, a.change(ctx, func(tx db.Tx, userID uuid.UUID) error {
		if own, err := passwordOf(ctx, tx, userID); err != nil {
			return err
		} else if own.Email == email {
			return problem.Invalid("This is already the address of your account.")
		}
		if err := a.saveLink(ctx, tx, email, forAddress, &userID); err != nil {
			return err
		}
		return limits.CountIn(ctx, tx, append(emailLimits(ctx, email, forAddress), changesOfUser.By(aboutAddress+"\n"+userID.String()))...)
	})
}

// findAddressLink returns the address that the person who asks wanted to have. A link that somebody
// else asked for never works: they could otherwise give their address to this account, or this
// address to theirs.
func (a *Auth) findAddressLink(ctx context.Context, token string) (string, error) {
	link, err := a.findLink(ctx, token)
	if err != nil {
		return "", err
	}
	if link.Purpose != forAddress {
		return "", errLinkGone
	}
	if *link.UserID != users.Current(ctx).UserID {
		return "", problem.New(http.StatusForbidden, "other_account",
			"Another account asked for this link. Sign in with that account, and open the link again. Did you not ask for it? Then do nothing.")
	}
	return link.Email, nil
}

func (a *Auth) AccountApiOpenAddress(ctx context.Context, request api.AccountApiOpenAddressRequestObject) (api.AccountApiOpenAddressResponseObject, error) {
	email, err := a.findAddressLink(ctx, request.Body.Token)
	return api.AccountApiOpenAddress200JSONResponse{Email: email}, err
}

func (a *Auth) AccountApiConfirmAddress(ctx context.Context, request api.AccountApiConfirmAddressRequestObject) (api.AccountApiConfirmAddressResponseObject, error) {
	email, err := a.findAddressLink(ctx, request.Body.Token)
	if err != nil {
		return nil, err
	}
	return api.AccountApiConfirmAddress204Response{}, a.change(ctx, func(tx db.Tx, userID uuid.UUID) error {
		q := queries.New(tx)
		_, err := q.UseEmailLink(ctx, queries.UseEmailLinkParams{TokenHash: secret.Hash(request.Body.Token), Now: db.Now()})
		if err := db.FoundOr(err, "use link", errLinkGone); err != nil {
			return err
		}
		if err := users.TakeAddress(ctx, tx, email, users.WithPassword); err != nil {
			return err
		}
		if err := a.notify(ctx, tx, userID, aboutAddress); err != nil {
			return err
		}
		if err := q.DeleteEmailLinksOf(ctx, &userID); err != nil {
			return fmt.Errorf("delete links of user: %w", err)
		}
		if err := q.DeleteEmailLinks(ctx, email); err != nil {
			return fmt.Errorf("delete links: %w", err)
		}
		if err := forgetAddress(ctx, tx, userID); err != nil {
			return err
		}
		if err := q.SetPasswordAddress(ctx, queries.SetPasswordAddressParams{UserID: userID, Email: email}); err != nil {
			return fmt.Errorf("save address: %w", err)
		}
		return users.SetAddress(ctx, tx, userID, email)
	}, email)
}

// withPassword runs fn when the password of an address is right. It takes the same time for an
// address without an account. What fn does is saved only when the password is still the same.
func withPassword[T any](ctx context.Context, a *Auth, email, password string, fn func(tx db.Tx, userID uuid.UUID) (T, error)) (T, error) {
	var nothing T
	from := visitorOf(ctx)
	mine, ofNetwork, ofAccount := passwordsFromSite.By(from.site+"\n"+email), passwordsFromNetwork.By(from.network), passwordsForAccount.By(email)
	if err := limits.Count(ctx, a.database, mine, ofNetwork, ofAccount); err != nil {
		return nothing, err
	}
	account, err := db.InCore(ctx, a.database, func(tx db.Tx) (queries.GetPasswordRow, error) { return queries.New(tx).GetPassword(ctx, email) })
	err = db.Found(err, "get password")
	unknown := errors.Is(err, db.ErrNotFound)
	if unknown {
		account.Hash = noAccount
	} else if err != nil {
		return nothing, err
	}
	fits, err := passwordFits(ctx, password, account.Hash)
	if err != nil {
		return nothing, err
	}
	if unknown || !fits {
		return nothing, errWrongPassword
	}
	return db.InCore(ctx, a.database, func(tx db.Tx) (T, error) {
		if err := db.FoundOr(users.Hold(ctx, tx, account.UserID), "sign in", errWrongPassword); err != nil {
			return nothing, err // also when it was deleted in the meantime
		}
		// Somebody may just have chosen a new password, which ends all sessions. This one must not escape.
		_, err := queries.New(tx).KeepPassword(ctx, queries.KeepPasswordParams(account))
		if err := db.FoundOr(err, "keep password", errWrongPassword); err != nil {
			return nothing, err
		}
		result, err := fn(tx, account.UserID)
		if err != nil {
			return nothing, err
		}
		// In the order of Count, so that these cannot wait for each other.
		if err := limits.Forget(ctx, tx, mine); err != nil {
			return nothing, err
		}
		return result, limits.TakeBack(ctx, tx, ofNetwork, ofAccount)
	})
}
