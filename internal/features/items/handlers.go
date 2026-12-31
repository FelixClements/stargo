// Package items is the example feature: a list of items for each user.
package items

import (
	"context"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/jobs"
	"example.com/myapp/internal/core/users"
	"example.com/myapp/internal/gen/api"
)

// Items answers the operations of items.tsp.
type Items struct {
	Database *db.Database
	Queue    *jobs.Queue
}

func (h Items) ItemsList(ctx context.Context, request api.ItemsListRequestObject) (api.ItemsListResponseObject, error) {
	cursor := ""
	if request.Params.Cursor != nil {
		cursor = *request.Params.Cursor
	}
	found, err := db.InTx(ctx, h.Database, func(tx db.Tx) (page, error) {
		return list(ctx, tx, users.Current(ctx), cursor, *request.Params.Limit)
	})
	if err != nil {
		return nil, err
	}
	response := api.ItemsList200JSONResponse{Items: make([]api.Item, len(found.Items)), NextCursor: nil}
	for i, item := range found.Items {
		response.Items[i] = itemResponse(item)
	}
	if found.Next != "" {
		response.NextCursor = &found.Next
	}
	return response, nil
}

func (h Items) ItemsCreate(ctx context.Context, request api.ItemsCreateRequestObject) (api.ItemsCreateResponseObject, error) {
	actor := users.Current(ctx)
	// One transaction: the item and the email job are both saved, or neither is.
	created, err := db.InTx(ctx, h.Database, func(tx db.Tx) (item, error) {
		created, err := create(ctx, tx, actor, request.Body.Name, request.Body.Note)
		if err != nil {
			return item{}, err
		}
		return created, h.Queue.Enqueue(ctx, tx, itemCreated{OwnerID: actor.UserID, ItemID: created.ID})
	})
	if err != nil {
		return nil, err
	}
	return api.ItemsCreate201JSONResponse(itemResponse(created)), nil
}

func (h Items) ItemsGet(ctx context.Context, request api.ItemsGetRequestObject) (api.ItemsGetResponseObject, error) {
	found, err := db.InTx(ctx, h.Database, func(tx db.Tx) (item, error) {
		return get(ctx, tx, users.Current(ctx), request.Id)
	})
	if err != nil {
		return nil, err
	}
	return api.ItemsGet200JSONResponse(itemResponse(found)), nil
}

func (h Items) ItemsUpdate(ctx context.Context, request api.ItemsUpdateRequestObject) (api.ItemsUpdateResponseObject, error) {
	updated, err := db.InTx(ctx, h.Database, func(tx db.Tx) (item, error) {
		return update(ctx, tx, users.Current(ctx), request.Id, request.Body.Version, request.Body.Name, request.Body.Note)
	})
	if err != nil {
		return nil, err
	}
	return api.ItemsUpdate200JSONResponse(itemResponse(updated)), nil
}

func (h Items) ItemsDelete(ctx context.Context, request api.ItemsDeleteRequestObject) (api.ItemsDeleteResponseObject, error) {
	return db.InTx(ctx, h.Database, func(tx db.Tx) (api.ItemsDelete204Response, error) {
		return api.ItemsDelete204Response{}, remove(ctx, tx, users.Current(ctx), request.Id)
	})
}

func (h Items) AdminItemsList(ctx context.Context, request api.AdminItemsListRequestObject) (api.AdminItemsListResponseObject, error) {
	admin, err := users.Current(ctx).AsAdmin()
	if err != nil {
		return nil, err
	}
	params := request.Params
	found, err := db.InTx(ctx, h.Database, func(tx db.Tx) (table, error) {
		return listAll(ctx, tx, admin, string(*params.Sort),
			*params.Direction == api.AdminItemsListParamsDirectionDesc, *params.Page, *params.PageSize)
	})
	if err != nil {
		return nil, err
	}
	response := api.AdminItemsList200JSONResponse{Items: make([]api.AdminItem, len(found.Items)), Total: int32(found.Total)}
	for i, item := range found.Items {
		response.Items[i] = api.AdminItem{
			Id: item.ID, Name: item.Name, Note: item.Note, Version: item.Version,
			CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt, OwnerEmail: item.OwnerEmail,
		}
	}
	return response, nil
}

func itemResponse(item item) api.Item {
	return api.Item{
		Id: item.ID, Name: item.Name, Note: item.Note, Version: item.Version,
		CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
	}
}
