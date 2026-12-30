package api

import (
	"context"

	"example.com/myapp/internal/api/gen"
	"example.com/myapp/internal/jobs"
	"example.com/myapp/internal/store"
)

func (s *Server) ItemsList(ctx context.Context, request gen.ItemsListRequestObject) (gen.ItemsListResponseObject, error) {
	cursor := ""
	if request.Params.Cursor != nil {
		cursor = *request.Params.Cursor
	}
	items, next, err := s.Store.ListItems(ctx, actorOf(ctx), cursor, *request.Params.Limit)
	if err != nil {
		return nil, err
	}
	response := gen.ItemsList200JSONResponse{Items: make([]gen.Item, len(items)), NextCursor: nil}
	for i, item := range items {
		response.Items[i] = itemResponse(item)
	}
	if next != "" {
		response.NextCursor = &next
	}
	return response, nil
}

func (s *Server) ItemsCreate(ctx context.Context, request gen.ItemsCreateRequestObject) (gen.ItemsCreateResponseObject, error) {
	actor := actorOf(ctx)
	var item store.Item
	// One transaction: the item and the email job are both saved, or neither is.
	err := s.Store.InTx(ctx, func(tx *store.Store) error {
		var err error
		item, err = tx.CreateItem(ctx, actor, request.Body.Name, request.Body.Note)
		if err != nil {
			return err
		}
		return s.Jobs.Enqueue(ctx, tx, jobs.ItemCreated{OwnerID: actor.UserID, ItemID: item.ID})
	})
	if err != nil {
		return nil, err
	}
	return gen.ItemsCreate201JSONResponse(itemResponse(item)), nil
}

func (s *Server) ItemsGet(ctx context.Context, request gen.ItemsGetRequestObject) (gen.ItemsGetResponseObject, error) {
	item, err := s.Store.GetItem(ctx, actorOf(ctx), request.Id)
	if err != nil {
		return nil, err
	}
	return gen.ItemsGet200JSONResponse(itemResponse(item)), nil
}

func (s *Server) ItemsUpdate(ctx context.Context, request gen.ItemsUpdateRequestObject) (gen.ItemsUpdateResponseObject, error) {
	item, err := s.Store.UpdateItem(ctx, actorOf(ctx), request.Id, request.Body.Version, request.Body.Name, request.Body.Note)
	if err != nil {
		return nil, err
	}
	return gen.ItemsUpdate200JSONResponse(itemResponse(item)), nil
}

func (s *Server) ItemsDelete(ctx context.Context, request gen.ItemsDeleteRequestObject) (gen.ItemsDeleteResponseObject, error) {
	if err := s.Store.DeleteItem(ctx, actorOf(ctx), request.Id); err != nil {
		return nil, err
	}
	return gen.ItemsDelete204Response{}, nil
}

func (s *Server) AdminItemsList(ctx context.Context, request gen.AdminItemsListRequestObject) (gen.AdminItemsListResponseObject, error) {
	admin, err := actorOf(ctx).AsAdmin()
	if err != nil {
		return nil, err
	}
	params := request.Params
	items, total, err := s.Store.ListAllItems(ctx, admin, string(*params.Sort),
		*params.Direction == gen.AdminItemsListParamsDirectionDesc, *params.Page, *params.PageSize)
	if err != nil {
		return nil, err
	}
	response := gen.AdminItemsList200JSONResponse{Items: make([]gen.AdminItem, len(items)), Total: int32(total)}
	for i, item := range items {
		response.Items[i] = gen.AdminItem{
			Id: item.ID, Name: item.Name, Note: item.Note, Version: item.Version,
			CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt, OwnerEmail: item.OwnerEmail,
		}
	}
	return response, nil
}

func itemResponse(item store.Item) gen.Item {
	return gen.Item{
		Id: item.ID, Name: item.Name, Note: item.Note, Version: item.Version,
		CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
	}
}
