package items

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/users"
	"example.com/myapp/internal/features/items/internal/queries"
)

type item struct {
	ID        uuid.UUID
	Name      string
	Note      string
	Version   int32
	CreatedAt time.Time
	UpdatedAt time.Time
}

func create(ctx context.Context, tx db.Tx, actor users.Actor, name, note string) (item, error) {
	row, err := queries.New(tx).CreateItem(ctx, queries.CreateItemParams{
		ID: db.NewID(), OwnerID: actor.UserID, Name: name, Note: note, Now: db.Now(),
	})
	if err != nil {
		return item{}, fmt.Errorf("create item: %w", err)
	}
	return fromRow(row), nil
}

// page is a part of the list. Next is the cursor for the next page, empty on the last one.
type page struct {
	Items []item
	Next  string
}

// list returns the actor's items, newest first.
func list(ctx context.Context, tx db.Tx, actor users.Actor, cursor string, limit int32) (page, error) {
	beforeTime, beforeID, err := db.DecodeCursor(cursor)
	if err != nil {
		return page{}, err
	}
	// One extra row tells whether there is a next page.
	rows, err := queries.New(tx).ListItems(ctx, queries.ListItemsParams{
		OwnerID: actor.UserID, BeforeCreatedAt: beforeTime, BeforeID: beforeID, MaxRows: limit + 1,
	})
	if err != nil {
		return page{}, fmt.Errorf("list items: %w", err)
	}
	next := ""
	if len(rows) > int(limit) {
		rows = rows[:limit]
		last := rows[limit-1]
		next = db.EncodeCursor(last.CreatedAt, last.ID)
	}
	items := make([]item, len(rows))
	for i, row := range rows {
		items[i] = fromRow(row)
	}
	return page{Items: items, Next: next}, nil
}

func get(ctx context.Context, tx db.Tx, actor users.Actor, id uuid.UUID) (item, error) {
	row, err := queries.New(tx).GetItem(ctx, queries.GetItemParams{ID: id, OwnerID: actor.UserID})
	return fromRow(row), db.Found(err, "get item")
}

// update changes the item if it still has the given version. Otherwise it returns a VersionConflictError.
func update(ctx context.Context, tx db.Tx, actor users.Actor, id uuid.UUID, version int32, name, note string) (item, error) {
	row, err := queries.New(tx).UpdateItem(ctx, queries.UpdateItemParams{
		ID: id, OwnerID: actor.UserID, Version: version, Name: name, Note: note, Now: db.Now(),
	})
	err = db.Found(err, "update item")
	if errors.Is(err, db.ErrNotFound) {
		current, err := get(ctx, tx, actor, id)
		if err != nil {
			return item{}, err
		}
		return item{}, db.VersionConflictError{Current: current.Version}
	}
	return fromRow(row), err
}

func remove(ctx context.Context, tx db.Tx, actor users.Actor, id uuid.UUID) error {
	count, err := queries.New(tx).DeleteItem(ctx, queries.DeleteItemParams{ID: id, OwnerID: actor.UserID})
	if err != nil {
		return fmt.Errorf("delete item: %w", err)
	}
	if count == 0 {
		return db.ErrNotFound
	}
	return nil
}

// table is a page of the administrators' table, with the number of items of all pages.
type table struct {
	Items []itemWithOwner
	Total int64
}

type itemWithOwner struct {
	item
	OwnerEmail string
}

// listAll returns the items of all users.
func listAll(ctx context.Context, tx db.Tx, admin users.Admin, sort string, descending bool, page, pageSize int32) (table, error) {
	if err := admin.Check(); err != nil {
		return table{}, err
	}
	total, err := queries.New(tx).CountAllItems(ctx)
	if err != nil {
		return table{}, fmt.Errorf("count items: %w", err)
	}
	rows, err := queries.New(tx).ListAllItems(ctx, queries.ListAllItemsParams{
		Sort: sort, Descending: descending, MaxRows: pageSize, SkipRows: (page - 1) * pageSize,
	})
	if err != nil {
		return table{}, fmt.Errorf("list all items: %w", err)
	}
	items := make([]itemWithOwner, len(rows))
	for i, row := range rows {
		items[i] = itemWithOwner{item: fromRow(row.Item), OwnerEmail: row.OwnerEmail}
	}
	return table{Items: items, Total: total}, nil
}

func fromRow(row queries.Item) item {
	return item{
		ID: row.ID, Name: row.Name, Note: row.Note, Version: row.Version,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}
