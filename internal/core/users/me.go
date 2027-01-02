package users

import (
	"context"
	"time"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/gen/api"
)

// MeApi answers the operations of me.tsp.
type MeApi struct {
	Welcome  teams.Welcome
	Database *db.Database
	Zone     *time.Location
}

func (h MeApi) MeApiGet(ctx context.Context, _ api.MeApiGetRequestObject) (api.MeApiGetResponseObject, error) {
	actor := Current(ctx)
	memberships, err := db.InCore(ctx, h.Database, func(tx db.Tx) ([]teams.Membership, error) {
		return teams.OfUser(ctx, tx, actor.UserID)
	})
	if err != nil {
		return nil, err
	}
	response := api.MeApiGet200JSONResponse{
		Id: actor.UserID, Email: actor.Email, Name: actor.Name, IsAdmin: actor.IsAdmin(),
		MayMakeTeam: h.Welcome.MayCreate(actor.IsAdmin()),
		SharedTeam:  h.Welcome.Shared(),
		TimeZone:    h.Zone.String(),
		Teams:       make([]api.MyTeam, len(memberships)),
	}
	for i, team := range memberships {
		response.Teams[i] = api.MyTeam{Id: team.ID, Name: team.Name, Role: api.Role(team.Role)}
	}
	return response, nil
}
