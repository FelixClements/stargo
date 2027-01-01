package items

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/files"
	"example.com/myapp/internal/features/items/internal/queries"
)

// Postgres itself hides the items of other teams, so nothing here has to ask for the team.

type item struct {
	ID         uuid.UUID
	Fields     fields
	CreatedBy  *uuid.UUID
	AuthorName *string
	Version    int32
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

type fields struct {
	Name            string
	Note            string
	Quantity        int32
	UnitPriceCents  int64
	DiscountPercent int32
}

func create(ctx context.Context, tx db.Tx, f fields) (item, error) {
	row, err := queries.New(tx).CreateItem(ctx, queries.CreateItemParams{
		ID: db.NewID(), Name: f.Name, Note: f.Note, Quantity: f.Quantity,
		UnitPriceCents: f.UnitPriceCents, DiscountPercent: f.DiscountPercent, Now: db.Now(),
	})
	if err != nil {
		return item{}, fmt.Errorf("create item: %w", err)
	}
	return get(ctx, tx, row.ID)
}

func get(ctx context.Context, tx db.Tx, id uuid.UUID) (item, error) {
	row, err := queries.New(tx).GetItem(ctx, id)
	return fromRow(row.Item, row.AuthorName), db.Found(err, "get item")
}

// table is one page, with the number of items on all pages.
type table struct {
	Items []item
	Count int64
}

type tableQuery struct {
	Search         *string
	Sort           string
	Descending     bool
	Page, PageSize int32
}

func list(ctx context.Context, tx db.Tx, q tableQuery) (table, error) {
	count, err := queries.New(tx).CountItems(ctx, q.Search)
	if err != nil {
		return table{}, fmt.Errorf("count items: %w", err)
	}
	rows, err := queries.New(tx).ListItems(ctx, queries.ListItemsParams{
		Search: q.Search, Sort: q.Sort, Descending: q.Descending,
		MaxRows: q.PageSize, SkipRows: (q.Page - 1) * q.PageSize,
	})
	if err != nil {
		return table{}, fmt.Errorf("list items: %w", err)
	}
	items := make([]item, len(rows))
	for i, row := range rows {
		items[i] = fromRow(row.Item, row.AuthorName)
	}
	return table{Items: items, Count: count}, nil
}

// update changes the item if it still has the given version. Otherwise it returns a VersionConflictError.
func update(ctx context.Context, tx db.Tx, id uuid.UUID, version int32, f fields) (item, error) {
	count, err := queries.New(tx).UpdateItem(ctx, queries.UpdateItemParams{
		ID: id, Version: version, Name: f.Name, Note: f.Note, Quantity: f.Quantity,
		UnitPriceCents: f.UnitPriceCents, DiscountPercent: f.DiscountPercent, Now: db.Now(),
	})
	if err != nil {
		return item{}, fmt.Errorf("update item: %w", err)
	}
	current, err := get(ctx, tx, id)
	if err == nil && count == 0 {
		return item{}, db.VersionConflictError{Current: current.Version}
	}
	return current, err
}

func remove(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	count, err := queries.New(tx).DeleteItem(ctx, id)
	return db.Changed(count, err, "delete item")
}

func listFiles(ctx context.Context, tx db.Tx, id uuid.UUID) ([]files.File, error) {
	if _, err := get(ctx, tx, id); err != nil {
		return nil, err
	}
	rows, err := queries.New(tx).ListItemFiles(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list files of item: %w", err)
	}
	found := make([]files.File, len(rows))
	for i, row := range rows {
		found[i] = files.File(row.File)
	}
	return found, nil
}

func getFile(ctx context.Context, tx db.Tx, id, fileID uuid.UUID) (files.File, error) {
	row, err := queries.New(tx).GetItemFile(ctx, queries.GetItemFileParams{ItemID: id, FileID: fileID})
	return files.File(row.File), db.Found(err, "get file of item")
}

func addFile(ctx context.Context, tx db.Tx, id, fileID uuid.UUID) error {
	count, err := queries.New(tx).AddItemFile(ctx, queries.AddItemFileParams{ItemID: id, FileID: fileID})
	return db.Changed(count, err, "add file to item")
}

// removeFile also removes what the app knows about the file: owns_files in the migration does that.
func removeFile(ctx context.Context, tx db.Tx, id, fileID uuid.UUID) error {
	count, err := queries.New(tx).DeleteItemFile(ctx, queries.DeleteItemFileParams{ItemID: id, FileID: fileID})
	return db.Changed(count, err, "delete file of item")
}

func fromRow(row queries.Item, authorName *string) item {
	return item{
		ID: row.ID,
		Fields: fields{
			Name: row.Name, Note: row.Note, Quantity: row.Quantity,
			UnitPriceCents: row.UnitPriceCents, DiscountPercent: row.DiscountPercent,
		},
		CreatedBy: row.CreatedBy, AuthorName: authorName, Version: row.Version,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}
