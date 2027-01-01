// Package app puts the features and the shared parts together.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"example.com/myapp/internal/core/alerts"
	"example.com/myapp/internal/core/auth"
	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/contract"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/files"
	"example.com/myapp/internal/core/jobs"
	"example.com/myapp/internal/core/server"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/web"
)

// NewHandler puts all routes together.
func NewHandler(config config.Config, database *db.Database, signIn *auth.Auth, welcome teams.Welcome, queue *jobs.Queue, store *files.Store, alarm *alerts.Alerts) (http.Handler, error) {
	apiHandler, err := contract.NewHandler(newFeatures(database, queue, store, config.TimeZone, signIn, welcome), database, signIn)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("/api/", apiHandler)
	mux.Handle("/auth/", signIn.Routes())
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := database.Ping(ctx); err != nil {
			slog.WarnContext(ctx, "not ready", "error", err)
			http.Error(w, "database not reachable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.Handle("/", web.Handler())

	sameSite := http.NewCrossOriginProtection()
	if err := sameSite.AddTrustedOrigin(config.PublicURL); err != nil {
		return nil, fmt.Errorf("PUBLIC_URL: %w", err)
	}
	sameSite.SetDenyHandler(http.HandlerFunc(contract.RefuseCrossSite))
	return server.Observe(config.TrustedProxies, alarm.RequestFailed, server.SecurityHeaders(config.Secure(), sameSite.Handler(mux))), nil
}
