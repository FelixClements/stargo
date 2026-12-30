package api

import (
	"context"

	"example.com/myapp/internal/api/gen"
)

func (s *Server) MeApiGet(ctx context.Context, _ gen.MeApiGetRequestObject) (gen.MeApiGetResponseObject, error) {
	actor := actorOf(ctx)
	return gen.MeApiGet200JSONResponse{
		Id: actor.UserID.String(), Email: actor.Email, Name: actor.Name, IsAdmin: actor.IsAdmin(),
	}, nil
}
