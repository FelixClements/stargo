// Package members lets people manage who is in their team, and with which role.
package members

import (
	"context"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/jobs"
	"example.com/myapp/internal/core/limits"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/users"
	"example.com/myapp/internal/gen/api"
)

// Api answers the operations of teams.tsp.
type Api struct {
	Welcome  teams.Welcome
	Database *db.Database
	Queue    *jobs.Queue
}

type none struct{}

// change runs fn when nobody else changes the people in the team. It gives fn the role that the
// person who asks has at that moment, because somebody may just have taken it away or blocked them.
func change(ctx context.Context, database *db.Database, fn func(tx db.Tx, team uuid.UUID, own teams.Role) error) error {
	member := teams.Current(ctx)
	_, err := db.InCore(ctx, database, func(tx db.Tx) (none, error) {
		if err := users.Hold(ctx, tx, member.UserID); err != nil {
			return none{}, err
		}
		if err := teams.Lock(ctx, tx, member.Team.ID()); err != nil {
			return none{}, err
		}
		own, err := teams.RoleOf(ctx, tx, member.Team.ID(), member.UserID)
		if err != nil {
			return none{}, err
		}
		return none{}, fn(tx, member.Team.ID(), own)
	})
	return err
}

var newTeams = limits.Limit{Name: "new team", Max: 20, Per: 24 * time.Hour}

func (h Api) TeamsApiCreate(ctx context.Context, request api.TeamsApiCreateRequestObject) (api.TeamsApiCreateResponseObject, error) {
	user := users.Current(ctx)
	if !h.Welcome.MayCreate(user.IsAdmin()) {
		return nil, teams.ErrNotAllowed
	}
	name, err := users.CleanName(request.Body.Name)
	if err != nil {
		return nil, err
	}
	id, err := db.InCore(ctx, h.Database, func(tx db.Tx) (uuid.UUID, error) {
		if err := users.Hold(ctx, tx, user.UserID); err != nil {
			return uuid.Nil, err
		}
		// Somebody may just have taken the rights of an administrator away.
		if isAdmin, err := user.StillAdmin(ctx, tx); err != nil {
			return uuid.Nil, err
		} else if !h.Welcome.MayCreate(isAdmin) {
			return uuid.Nil, teams.ErrNotAllowed
		}
		if err := limits.CountIn(ctx, tx, newTeams.By(user.UserID.String())); err != nil {
			return uuid.Nil, err
		}
		return teams.Create(ctx, tx, name, user.UserID)
	})
	return api.TeamsApiCreate201JSONResponse{Id: id}, err
}

func (h Api) TeamsApiRename(ctx context.Context, request api.TeamsApiRenameRequestObject) (api.TeamsApiRenameResponseObject, error) {
	name, err := users.CleanName(request.Body.Name)
	if err != nil {
		return nil, err
	}
	return api.TeamsApiRename204Response{}, change(ctx, h.Database, func(tx db.Tx, team uuid.UUID, own teams.Role) error {
		if own != teams.RoleOwner {
			return teams.ErrNotAllowed
		}
		return teams.Rename(ctx, tx, team, name)
	})
}

func (h Api) TeamsApiDelete(ctx context.Context, _ api.TeamsApiDeleteRequestObject) (api.TeamsApiDeleteResponseObject, error) {
	return api.TeamsApiDelete204Response{}, change(ctx, h.Database, func(tx db.Tx, team uuid.UUID, own teams.Role) error {
		if own != teams.RoleOwner {
			return teams.ErrNotAllowed
		}
		return teams.Delete(ctx, tx, team)
	})
}

func (h Api) MembersApiList(ctx context.Context, _ api.MembersApiListRequestObject) (api.MembersApiListResponseObject, error) {
	member := teams.Current(ctx)
	found, err := db.InCore(ctx, h.Database, func(tx db.Tx) ([]teams.Colleague, error) {
		return teams.Members(ctx, tx, member.Team.ID())
	})
	if err != nil {
		return nil, err
	}
	response := api.MembersApiList200JSONResponse{Members: make([]api.TeamMember, len(found))}
	for i, person := range found {
		response.Members[i] = api.TeamMember{
			UserId: person.UserID, Name: person.Name, Email: person.Email, Role: api.Role(person.Role),
			MayChange: mayRemove(member.Role, person.Role),
		}
	}
	return response, nil
}

func (h Api) MembersApiChangeRole(ctx context.Context, request api.MembersApiChangeRoleRequestObject) (api.MembersApiChangeRoleResponseObject, error) {
	next := teams.Role(request.Body.Role)
	return api.MembersApiChangeRole204Response{}, change(ctx, h.Database, func(tx db.Tx, team uuid.UUID, own teams.Role) error {
		current, err := teams.RoleOf(ctx, tx, team, request.Id)
		if err != nil {
			return err
		}
		if !mayChangeRole(own, current, next) {
			return teams.ErrNotAllowed
		}
		if err := teams.SetRole(ctx, tx, team, request.Id, next); err != nil {
			return err
		}
		// The invitations that this person could not send any more stop working too.
		return queries.New(tx).DeleteInvitationsOf(ctx, queries.DeleteInvitationsOfParams{TeamID: team, InvitedBy: request.Id, AllowedRoles: canGive(next)})
	})
}

func (h Api) MembersApiRemove(ctx context.Context, request api.MembersApiRemoveRequestObject) (api.MembersApiRemoveResponseObject, error) {
	self := teams.Current(ctx).UserID
	return api.MembersApiRemove204Response{}, change(ctx, h.Database, func(tx db.Tx, team uuid.UUID, own teams.Role) error {
		role, err := teams.RoleOf(ctx, tx, team, request.Id)
		if err != nil {
			return err
		}
		if request.Id != self && !mayRemove(own, role) {
			return teams.ErrNotAllowed
		}
		return teams.Remove(ctx, tx, team, request.Id)
	})
}
