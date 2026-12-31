// Package items is the example feature: things with a price, which a team keeps together.
package items

import (
	"context"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/jobs"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/gen/api"
)

// Items answers the operations of items.tsp.
type Items struct{ Queue *jobs.Queue }

func (h Items) ItemsList(ctx context.Context, request api.ItemsListRequestObject) (api.ItemsListResponseObject, error) {
	member, params := teams.Current(ctx), request.Params
	search := ""
	if params.Search != nil {
		search = *params.Search
	}
	found, err := db.InTx(ctx, member.Team, func(tx db.Tx) (table, error) {
		return list(ctx, tx, tableQuery{
			Search: search, Sort: string(*params.Sort), Descending: *params.Direction == api.ItemsListParamsDirectionDesc,
			Page: *params.Page, PageSize: *params.PageSize,
		})
	})
	if err != nil {
		return nil, err
	}
	response := api.ItemsList200JSONResponse{Items: make([]api.Item, len(found.Items)), Count: int32(found.Count)}
	for i, item := range found.Items {
		response.Items[i] = itemResponse(member, item)
	}
	return response, nil
}

func (h Items) ItemsCreate(ctx context.Context, request api.ItemsCreateRequestObject) (api.ItemsCreateResponseObject, error) {
	member, body := teams.Current(ctx), request.Body
	// One transaction: the item and the email job are both saved, or neither is.
	created, err := db.InTx(ctx, member.Team, func(tx db.Tx) (item, error) {
		created, err := create(ctx, tx, fields{
			Name: body.Name, Note: body.Note, Quantity: body.Quantity,
			UnitPriceCents: body.UnitPriceCents, DiscountPercent: body.DiscountPercent,
		})
		if err != nil {
			return item{}, err
		}
		return created, h.Queue.Enqueue(ctx, tx, itemCreated{ItemID: created.ID})
	})
	if err != nil {
		return nil, err
	}
	return api.ItemsCreate201JSONResponse(itemResponse(member, created)), nil
}

func (h Items) ItemsGet(ctx context.Context, request api.ItemsGetRequestObject) (api.ItemsGetResponseObject, error) {
	member := teams.Current(ctx)
	found, err := db.InTx(ctx, member.Team, func(tx db.Tx) (item, error) { return get(ctx, tx, request.Id) })
	if err != nil {
		return nil, err
	}
	return api.ItemsGet200JSONResponse(itemResponse(member, found)), nil
}

func (h Items) ItemsUpdate(ctx context.Context, request api.ItemsUpdateRequestObject) (api.ItemsUpdateResponseObject, error) {
	member, body := teams.Current(ctx), request.Body
	updated, err := db.InTx(ctx, member.Team, func(tx db.Tx) (item, error) {
		if err := checkMayChange(ctx, tx, member, request.Id); err != nil {
			return item{}, err
		}
		return update(ctx, tx, request.Id, body.Version, fields{
			Name: body.Name, Note: body.Note, Quantity: body.Quantity,
			UnitPriceCents: body.UnitPriceCents, DiscountPercent: body.DiscountPercent,
		})
	})
	if err != nil {
		return nil, err
	}
	return api.ItemsUpdate200JSONResponse(itemResponse(member, updated)), nil
}

func (h Items) ItemsDelete(ctx context.Context, request api.ItemsDeleteRequestObject) (api.ItemsDeleteResponseObject, error) {
	member := teams.Current(ctx)
	return db.InTx(ctx, member.Team, func(tx db.Tx) (api.ItemsDelete204Response, error) {
		if err := checkMayChange(ctx, tx, member, request.Id); err != nil {
			return api.ItemsDelete204Response{}, err
		}
		return api.ItemsDelete204Response{}, remove(ctx, tx, request.Id)
	})
}

func checkMayChange(ctx context.Context, tx db.Tx, member teams.Member, id uuid.UUID) error {
	current, err := get(ctx, tx, id)
	if err != nil {
		return err
	}
	if !mayChange(member.Role, member.UserID, current.CreatedBy) {
		return teams.ErrNotAllowed
	}
	return nil
}

func itemResponse(member teams.Member, item item) api.Item {
	return api.Item{
		Id: item.ID, Name: item.Fields.Name, Note: item.Fields.Note, Quantity: item.Fields.Quantity,
		UnitPriceCents: item.Fields.UnitPriceCents, DiscountPercent: item.Fields.DiscountPercent,
		TotalCents: totalCents(item.Fields.Quantity, item.Fields.UnitPriceCents, item.Fields.DiscountPercent),
		AuthorName: item.AuthorName, MayChange: mayChange(member.Role, member.UserID, item.CreatedBy),
		Version: item.Version, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
	}
}
