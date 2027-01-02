// Package history shows who changed what. Postgres itself writes the history of each table that has
// keep_history in its migration, in the same transaction as the change. The app can only read it.
//
// It has the old and the new values, so what somebody deletes stays readable here for a year. Use the
// hidden columns of keep_history for what may not. Passwords, sessions and other tables of core have
// no history.
package history

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/gen/api"
)

// HistoryApi answers the operation of history.tsp.
type HistoryApi struct{}

func (HistoryApi) HistoryApiList(ctx context.Context, request api.HistoryApiListRequestObject) (api.HistoryApiListResponseObject, error) {
	page, err := db.InTx(ctx, teams.Current(ctx).Team, func(tx db.Tx) (api.HistoryPage, error) {
		return list(ctx, tx, nil, request.Params.Cursor, *request.Params.Limit)
	})
	return api.HistoryApiList200JSONResponse(page), err
}

// OfRecord is the history of one record, for a feature that shows it. First check that the person who
// asks may see the record.
func OfRecord(ctx context.Context, tx db.Tx, id uuid.UUID, cursor *string, limit int32) (api.HistoryPage, error) {
	return list(ctx, tx, &id, cursor, limit)
}

func list(ctx context.Context, tx db.Tx, record *uuid.UUID, cursor *string, limit int32) (api.HistoryPage, error) {
	if cursor == nil {
		cursor = new("")
	}
	_, before, err := db.DecodeCursor(*cursor)
	if err != nil {
		return api.HistoryPage{}, err
	}
	// One extra row tells whether there is a next page.
	rows, err := queries.New(tx).ListHistory(ctx, queries.ListHistoryParams{RecordID: record, Before: before, MaxRows: limit + 1})
	if err != nil {
		return api.HistoryPage{}, fmt.Errorf("list history: %w", err)
	}
	page := api.HistoryPage{Entries: make([]api.HistoryEntry, 0, len(rows)), NextCursor: nil}
	if len(rows) > int(limit) {
		rows = rows[:limit]
		last := rows[limit-1].History
		page.NextCursor = new(db.EncodeCursor(last.CreatedAt, last.ID))
	}
	for _, row := range rows {
		changes, err := changes(row.History.Changes)
		if err != nil {
			return api.HistoryPage{}, err
		}
		page.Entries = append(page.Entries, api.HistoryEntry{
			Id: row.History.ID, Table: row.History.TableName, RecordId: row.History.RecordID, RecordName: row.History.RecordName,
			Action: api.HistoryEntryAction(row.History.Action), Changes: changes,
			PersonName: row.Person, ByApp: row.History.ByApp, CreatedAt: row.History.CreatedAt,
		})
	}
	return page, nil
}

// changes reads what record_history in the migration wrote: {"name": ["Lamp", "Desk lamp"], "secret": null}.
func changes(raw []byte) ([]api.HistoryChange, error) {
	var byColumn map[string][]any
	if err := json.Unmarshal(raw, &byColumn); err != nil {
		return nil, fmt.Errorf("read history: %w", err)
	}
	result := []api.HistoryChange{}
	for _, column := range slices.Sorted(maps.Keys(byColumn)) {
		change := api.HistoryChange{Field: column, Hidden: true, Before: nil, After: nil}
		if values := byColumn[column]; len(values) == 2 {
			change = api.HistoryChange{Field: column, Hidden: false, Before: values[0], After: values[1]}
		}
		result = append(result, change)
	}
	return result, nil
}

// Forget deletes what is older than a year.
func Forget(ctx context.Context, tx db.Tx) error {
	if err := queries.New(tx).ForgetHistory(ctx); err != nil {
		return fmt.Errorf("forget old history: %w", err)
	}
	return nil
}
