package users

import (
	"context"

	"example.com/myapp/internal/gen/api"
)

// MeApi answers the operations of me.tsp.
type MeApi struct{}

func (MeApi) MeApiGet(ctx context.Context, _ api.MeApiGetRequestObject) (api.MeApiGetResponseObject, error) {
	actor := Current(ctx)
	return api.MeApiGet200JSONResponse{
		Id: actor.UserID.String(), Email: actor.Email, Name: actor.Name, IsAdmin: actor.IsAdmin(),
	}, nil
}
