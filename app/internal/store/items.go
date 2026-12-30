package store

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/store/gen"
)

type Item struct {
	ID        uuid.UUID
	Name      string
	Note      string
	Version   int32
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (s *Store) CreateItem(ctx context.Context, actor Actor, name, note string) (Item, error) {
	row, err := s.q.CreateItem(ctx, gen.CreateItemParams{
		ID: newID(), OwnerID: actor.UserID, Name: name, Note: note, Now: now(),
	})
	if err != nil {
		return Item{}, fmt.Errorf("create item: %w", err)
	}
	return item(row), nil
}

// ListItems returns the actor's items, newest first, and the cursor for the
// next page. The cursor is empty on the last page.
func (s *Store) ListItems(ctx context.Context, actor Actor, cursor string, limit int32) ([]Item, string, error) {
	beforeTime, beforeID, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	// One extra row tells whether there is a next page.
	rows, err := s.q.ListItems(ctx, gen.ListItemsParams{
		OwnerID: actor.UserID, BeforeCreatedAt: beforeTime, BeforeID: beforeID, MaxRows: limit + 1,
	})
	if err != nil {
		return nil, "", fmt.Errorf("list items: %w", err)
	}
	next := ""
	if len(rows) > int(limit) {
		rows = rows[:limit]
		last := rows[limit-1]
		next = encodeCursor(last.CreatedAt, last.ID)
	}
	items := make([]Item, len(rows))
	for i, row := range rows {
		items[i] = item(row)
	}
	return items, next, nil
}

func (s *Store) GetItem(ctx context.Context, actor Actor, id uuid.UUID) (Item, error) {
	row, err := s.q.GetItem(ctx, gen.GetItemParams{ID: id, OwnerID: actor.UserID})
	if isNoRows(err) {
		return Item{}, ErrNotFound
	}
	if err != nil {
		return Item{}, fmt.Errorf("get item: %w", err)
	}
	return item(row), nil
}

// UpdateItem changes the item if it still has the given version. Otherwise it returns a VersionConflictError.
func (s *Store) UpdateItem(ctx context.Context, actor Actor, id uuid.UUID, version int32, name, note string) (Item, error) {
	row, err := s.q.UpdateItem(ctx, gen.UpdateItemParams{
		ID: id, OwnerID: actor.UserID, Version: version, Name: name, Note: note, Now: now(),
	})
	if isNoRows(err) {
		current, err := s.GetItem(ctx, actor, id)
		if err != nil {
			return Item{}, err
		}
		return Item{}, VersionConflictError{Current: current.Version}
	}
	if err != nil {
		return Item{}, fmt.Errorf("update item: %w", err)
	}
	return item(row), nil
}

func (s *Store) DeleteItem(ctx context.Context, actor Actor, id uuid.UUID) error {
	count, err := s.q.DeleteItem(ctx, gen.DeleteItemParams{ID: id, OwnerID: actor.UserID})
	if err != nil {
		return fmt.Errorf("delete item: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

// ItemWithOwner is a row of the administrators' table.
type ItemWithOwner struct {
	Item
	OwnerEmail string
}

// ListAllItems returns the items of all users.
func (s *Store) ListAllItems(ctx context.Context, admin Admin, sort string, descending bool, page, pageSize int32) ([]ItemWithOwner, int64, error) {
	if err := admin.Check(); err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountAllItems(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count items: %w", err)
	}
	rows, err := s.q.ListAllItems(ctx, gen.ListAllItemsParams{
		Sort: sort, Descending: descending, MaxRows: pageSize, SkipRows: (page - 1) * pageSize,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list all items: %w", err)
	}
	items := make([]ItemWithOwner, len(rows))
	for i, row := range rows {
		items[i] = ItemWithOwner{Item: item(row.Item), OwnerEmail: row.OwnerEmail}
	}
	return items, total, nil
}

func item(row gen.Item) Item {
	return Item{
		ID: row.ID, Name: row.Name, Note: row.Note, Version: row.Version,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}
