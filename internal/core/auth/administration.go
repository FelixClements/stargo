package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/members"
	"example.com/myapp/internal/core/problem"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/users"
	"example.com/myapp/internal/gen/api"
)

// An administrator sees people and teams, but nothing that a team made. There is no way to sign in
// as somebody else, to choose their password or to change their address.

// Block keeps somebody out at once: their sessions, links and the invitations they sent end. A job
// that still waits looks at this too. Call it after users.LockAccounts.
func Block(ctx context.Context, tx db.Tx, userID uuid.UUID) error {
	if err := users.Block(ctx, tx, userID); err != nil {
		return err
	}
	if _, err := DeleteUserSessions(ctx, tx, userID); err != nil {
		return fmt.Errorf("end sessions: %w", err)
	}
	if err := queries.New(tx).DeleteEmailLinksOf(ctx, &userID); err != nil {
		return fmt.Errorf("delete links of user: %w", err)
	}
	return members.WithdrawAll(ctx, tx, userID)
}

// administer runs fn for an administrator who showed not long ago who they are, and who still has
// these rights: somebody may just have taken them away. All such changes take turns.
func (a *Auth) administer(ctx context.Context, fn func(tx db.Tx) error) error {
	_, err := db.InCore(ctx, a.database, func(tx db.Tx) (none, error) {
		if err := users.LockAccounts(ctx, tx); err != nil {
			return none{}, err
		}
		if err := a.checkProof(ctx, tx); err != nil {
			return none{}, err
		}
		if rights, err := users.RightsOf(ctx, tx, users.Current(ctx).UserID); err != nil {
			return none{}, err
		} else if rights == (users.Rights{}) {
			return none{}, teams.ErrNotAllowed
		}
		return none{}, fn(tx)
	})
	return err
}

func (a *Auth) UsersApiList(ctx context.Context, request api.UsersApiListRequestObject) (api.UsersApiListResponseObject, error) {
	search, limit, offset := page(request.Params.Search, request.Params.Page, request.Params.PageSize)
	return db.InCore(ctx, a.database, func(tx db.Tx) (api.UsersApiList200JSONResponse, error) {
		q := queries.New(tx)
		count, err := q.CountUsers(ctx, search)
		if err != nil {
			return api.UsersApiList200JSONResponse{}, fmt.Errorf("count users: %w", err)
		}
		rows, err := q.ListUsers(ctx, queries.ListUsersParams{Search: search, MaxRows: limit, SkipRows: offset})
		if err != nil {
			return api.UsersApiList200JSONResponse{}, fmt.Errorf("list users: %w", err)
		}
		answer := api.UsersApiList200JSONResponse{Users: make([]api.UserSummary, len(rows)), Count: int32(count)}
		for i, row := range rows {
			user := row.User
			answer.Users[i] = api.UserSummary{
				Id: user.ID, Name: user.Name, Email: user.Email, IsAdmin: row.IsAdmin, IsBlocked: user.BlockedAt != nil, CreatedAt: user.CreatedAt,
			}
		}
		return answer, nil
	})
}

func page(search *string, number, size *int32) (text string, limit, offset int32) {
	if search != nil {
		text = *search
	}
	return text, *size, (*number - 1) * *size
}

func (a *Auth) UsersApiGet(ctx context.Context, request api.UsersApiGetRequestObject) (api.UsersApiGetResponseObject, error) {
	return db.InCore(ctx, a.database, func(tx db.Tx) (api.UsersApiGet200JSONResponse, error) {
		var none api.UsersApiGet200JSONResponse
		user, err := queries.New(tx).DescribeUser(ctx, request.Id)
		if err := db.Found(err, "get user"); err != nil {
			return none, err
		}
		rights, err := users.RightsOf(ctx, tx, request.Id)
		if err != nil {
			return none, err
		}
		isChecked, err := users.OwnsAddress(ctx, tx, users.Person{UserID: user.ID, Name: user.Name, Email: user.Email}, true)
		if err != nil {
			return none, err
		}
		own, err := accountTeams(ctx, tx, request.Id)
		return api.UsersApiGet200JSONResponse{
			Id: user.ID, Name: user.Name, Email: user.Email, CreatedAt: user.CreatedAt, IsBlocked: user.BlockedAt != nil,
			IsAdmin: rights != users.Rights{}, IsAdminBySso: rights.OfSSO, IsAddressChecked: isChecked,
			HasPassword: user.HasPassword, HasSso: user.HasSso, Sessions: user.Sessions, Teams: own,
		}, err
	})
}

// keepAdministrator is only about yourself. After a change to somebody else, you are still there.
// Even the only one with rights of the app can turn out to be somebody who must go.
func (a *Auth) keepAdministrator(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	if id != users.Current(ctx).UserID {
		return nil
	}
	return users.KeepAdministrator(ctx, tx, id, a.ways())
}

func (a *Auth) UsersApiBlock(ctx context.Context, request api.UsersApiBlockRequestObject) (api.UsersApiBlockResponseObject, error) {
	err := a.administer(ctx, func(tx db.Tx) error {
		if err := a.keepAdministrator(ctx, tx, request.Id); err != nil {
			return err
		}
		return Block(ctx, tx, request.Id)
	})
	if err != nil {
		return nil, err
	}
	slog.InfoContext(ctx, "administrator blocked a user", "admin_id", users.Current(ctx).UserID, "user_id", request.Id)
	return api.UsersApiBlock204Response{}, nil
}

func (a *Auth) UsersApiUnblock(ctx context.Context, request api.UsersApiUnblockRequestObject) (api.UsersApiUnblockResponseObject, error) {
	if err := a.administer(ctx, func(tx db.Tx) error { return users.Unblock(ctx, tx, request.Id) }); err != nil {
		return nil, err
	}
	slog.InfoContext(ctx, "administrator unblocked a user", "admin_id", users.Current(ctx).UserID, "user_id", request.Id)
	return api.UsersApiUnblock204Response{}, nil
}

func (a *Auth) UsersApiMakeAdministrator(ctx context.Context, request api.UsersApiMakeAdministratorRequestObject) (api.UsersApiMakeAdministratorResponseObject, error) {
	if err := a.administer(ctx, func(tx db.Tx) error { return users.MakeAdministrator(ctx, tx, request.Id) }); err != nil {
		return nil, err
	}
	slog.InfoContext(ctx, "administrator gave administrator rights", "admin_id", users.Current(ctx).UserID, "user_id", request.Id)
	return api.UsersApiMakeAdministrator204Response{}, nil
}

func (a *Auth) UsersApiRemoveAdministrator(ctx context.Context, request api.UsersApiRemoveAdministratorRequestObject) (api.UsersApiRemoveAdministratorResponseObject, error) {
	err := a.administer(ctx, func(tx db.Tx) error {
		if _, err := users.Get(ctx, tx, request.Id); err != nil {
			return err
		}
		if rights, err := users.RightsOf(ctx, tx, request.Id); err != nil {
			return err
		} else if !rights.OfApp && rights.OfSSO {
			return problem.New(http.StatusConflict, "rights_from_sso", "These rights come from single sign-on. Take them away at the sign-in service. That works from the next sign-in, so also end the sessions here.")
		}
		if err := a.keepAdministrator(ctx, tx, request.Id); err != nil {
			return err
		}
		return users.RemoveAdministrator(ctx, tx, request.Id)
	})
	if err != nil {
		return nil, err
	}
	slog.InfoContext(ctx, "administrator took administrator rights away", "admin_id", users.Current(ctx).UserID, "user_id", request.Id)
	return api.UsersApiRemoveAdministrator204Response{}, nil
}

func (a *Auth) UsersApiEndSessions(ctx context.Context, request api.UsersApiEndSessionsRequestObject) (api.UsersApiEndSessionsResponseObject, error) {
	err := a.administer(ctx, func(tx db.Tx) error {
		// A sign-in that is almost done must not escape.
		if err := users.HoldForChange(ctx, tx, request.Id); err != nil && !errors.Is(err, users.ErrBlocked) {
			return err
		}
		_, err := DeleteUserSessions(ctx, tx, request.Id)
		return err
	})
	if err != nil {
		return nil, err
	}
	slog.InfoContext(ctx, "administrator ended the sessions of a user", "admin_id", users.Current(ctx).UserID, "user_id", request.Id)
	return api.UsersApiEndSessions204Response{}, nil
}

func (a *Auth) OtherTeamsApiList(ctx context.Context, request api.OtherTeamsApiListRequestObject) (api.OtherTeamsApiListResponseObject, error) {
	search, limit, offset := page(request.Params.Search, request.Params.Page, request.Params.PageSize)
	return db.InCore(ctx, a.database, func(tx db.Tx) (api.OtherTeamsApiList200JSONResponse, error) {
		found, count, err := teams.Others(ctx, tx, search, limit, offset)
		answer := api.OtherTeamsApiList200JSONResponse{Teams: make([]api.TeamSummary, len(found)), Count: count}
		for i, team := range found {
			answer.Teams[i] = api.TeamSummary{Id: team.ID, Name: team.Name, People: team.People, CreatedAt: team.CreatedAt}
		}
		return answer, err
	})
}

func (a *Auth) OtherTeamsApiDelete(ctx context.Context, request api.OtherTeamsApiDeleteRequestObject) (api.OtherTeamsApiDeleteResponseObject, error) {
	err := a.administer(ctx, func(tx db.Tx) error {
		if err := teams.Lock(ctx, tx, request.Id); err != nil {
			return err
		}
		return teams.Delete(ctx, tx, request.Id)
	})
	if err != nil {
		return nil, err
	}
	slog.InfoContext(ctx, "administrator deleted a team", "admin_id", users.Current(ctx).UserID, "team_id", request.Id)
	return api.OtherTeamsApiDelete204Response{}, nil
}
