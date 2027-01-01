// Package items is the example feature: things with a price, which a team keeps together.
package items

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/excel"
	"example.com/myapp/internal/core/files"
	"example.com/myapp/internal/core/history"
	"example.com/myapp/internal/core/jobs"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/gen/api"
)

// Items answers the operations of items.tsp.
type Items struct {
	Queue *jobs.Queue
	Files *files.Store
	Zone  *time.Location
}

func (h Items) ItemsList(ctx context.Context, request api.ItemsListRequestObject) (api.ItemsListResponseObject, error) {
	member, params := teams.Current(ctx), request.Params
	found, err := db.InTx(ctx, member.Team, func(tx db.Tx) (table, error) {
		return list(ctx, tx, tableQuery{
			Search: params.Search, Sort: string(*params.Sort), Descending: *params.Direction == api.ItemsListParamsDirectionDesc,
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

type exportAnswer struct{ excel.File }

func (a exportAnswer) VisitItemsExportResponse(w http.ResponseWriter) error { return a.Send(w) }

func (h Items) ItemsExport(ctx context.Context, request api.ItemsExportRequestObject) (api.ItemsExportResponseObject, error) {
	params := request.Params
	file, err := excel.New("Items", columns(h.Zone), func() ([]item, error) {
		found, err := db.InTx(ctx, teams.Current(ctx).Team, func(tx db.Tx) (table, error) {
			return list(ctx, tx, tableQuery{
				Search: params.Search, Sort: string(*params.Sort), Descending: *params.Direction == api.ItemsExportParamsDirectionDesc,
				Page: 1, PageSize: excel.MaxRows + 1,
			})
		})
		return found.Items, err
	})
	return exportAnswer{file}, err
}

func columns(zone *time.Location) []excel.Column[item] {
	return []excel.Column[item]{
		excel.Text("Name", func(i item) string { return i.Fields.Name }),
		excel.Number("Quantity", func(i item) int32 { return i.Fields.Quantity }),
		excel.Money("Price", func(i item) int64 { return i.Fields.UnitPriceCents }),
		excel.Percent("Discount", func(i item) int32 { return i.Fields.DiscountPercent }),
		excel.Money("Total", func(i item) int64 {
			return totalCents(i.Fields.Quantity, i.Fields.UnitPriceCents, i.Fields.DiscountPercent)
		}),
		excel.Text("Added by", func(i item) string {
			if i.AuthorName == nil {
				return ""
			}
			return *i.AuthorName
		}),
		excel.Time("Added", zone, func(i item) time.Time { return i.CreatedAt }),
		excel.Text("Note", func(i item) string { return i.Fields.Note }),
	}
}

func (h Items) ItemsHistory(ctx context.Context, request api.ItemsHistoryRequestObject) (api.ItemsHistoryResponseObject, error) {
	page, err := db.InTx(ctx, teams.Current(ctx).Team, func(tx db.Tx) (api.HistoryPage, error) {
		if _, err := get(ctx, tx, request.Id); err != nil {
			return api.HistoryPage{}, err
		}
		return history.OfRecord(ctx, tx, request.Id, request.Params.Cursor, *request.Params.Limit)
	})
	if err != nil {
		return nil, err
	}
	return api.ItemsHistory200JSONResponse(page), nil
}

func (h Items) ItemsFiles(ctx context.Context, request api.ItemsFilesRequestObject) (api.ItemsFilesResponseObject, error) {
	found, err := db.InTx(ctx, teams.Current(ctx).Team, func(tx db.Tx) ([]files.File, error) { return listFiles(ctx, tx, request.Id) })
	if err != nil {
		return nil, err
	}
	response := api.ItemsFiles200JSONResponse{Files: make([]api.File, len(found))}
	for i, file := range found {
		response.Files[i] = files.Response(file)
	}
	return response, nil
}

func (h Items) ItemsAddFile(ctx context.Context, request api.ItemsAddFileRequestObject) (api.ItemsAddFileResponseObject, error) {
	member := teams.Current(ctx)
	mayChange := func(tx db.Tx) error { return checkMayChange(ctx, tx, member, request.Id) }
	link := func(tx db.Tx, file files.File) error { return addFile(ctx, tx, request.Id, file.ID) }
	file, err := h.Files.Add(ctx, member, request.Params.Name, request.Body, mayChange, link)
	if err != nil {
		return nil, err
	}
	return api.ItemsAddFile201JSONResponse(files.Response(file)), nil
}

type fileAnswer struct{ files.Content }

func (a fileAnswer) VisitItemsGetFileResponse(w http.ResponseWriter) error { return a.Send(w) }

func (h Items) ItemsGetFile(ctx context.Context, request api.ItemsGetFileRequestObject) (api.ItemsGetFileResponseObject, error) {
	file, err := db.InTx(ctx, teams.Current(ctx).Team, func(tx db.Tx) (files.File, error) { return getFile(ctx, tx, request.Id, request.FileId) })
	if err != nil {
		return nil, err
	}
	content, err := h.Files.Open(ctx, file)
	if err != nil {
		return nil, err
	}
	return fileAnswer{content}, nil
}

func (h Items) ItemsDeleteFile(ctx context.Context, request api.ItemsDeleteFileRequestObject) (api.ItemsDeleteFileResponseObject, error) {
	member := teams.Current(ctx)
	return db.InTx(ctx, member.Team, func(tx db.Tx) (api.ItemsDeleteFile204Response, error) {
		if err := checkMayChange(ctx, tx, member, request.Id); err != nil {
			return api.ItemsDeleteFile204Response{}, err
		}
		return api.ItemsDeleteFile204Response{}, removeFile(ctx, tx, request.Id, request.FileId)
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
