// Package browsererrors puts mistakes in the pages in the same log as those of the server.
package browsererrors

import (
	"context"
	"log/slog"
	"time"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/limits"
	"example.com/myapp/internal/core/server"
	"example.com/myapp/internal/gen/api"
)

// Anybody can send these, so nobody may fill the log.
var (
	ofVisitor = limits.Limit{Name: "browser errors", Max: 20, Per: time.Hour}
	ofAll     = limits.Limit{Name: "browser errors of all", Max: 500, Per: time.Hour}
)

// BrowserErrors answers the operation of browser_errors.tsp.
type BrowserErrors struct{ Database *db.Database }

func (h BrowserErrors) BrowserErrorsReport(ctx context.Context, request api.BrowserErrorsReportRequestObject) (api.BrowserErrorsReportResponseObject, error) {
	if err := limits.Count(ctx, h.Database, ofVisitor.By(server.Network(server.VisitorIP(ctx))), ofAll.By("")); err != nil {
		return nil, err
	}
	mistake, place, page := forLog(*request.Body)
	slog.ErrorContext(ctx, "browser error", "error", mistake, "cause", place, "path", page, "request_id", server.RequestID(ctx))
	return api.BrowserErrorsReport204Response{}, nil
}

// forLog gives what may be in the log. Other requests can have personal data and never come there. This
// one is an exception: the contract refuses everything that does not look like a mistake in the code.
func forLog(found api.BrowserError) (mistake, place, page string) {
	return found.Name + ": " + found.Message, found.Stack, found.Page
}
