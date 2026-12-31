package api

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"example.com/myapp/internal/api/gen"
	"example.com/myapp/internal/platform"
	"example.com/myapp/internal/store"
)

func writeProblem(w http.ResponseWriter, r *http.Request, status int, code, title string, detail *string) {
	send(w, r, gen.Problem{
		Status: int32(status), Code: code, Title: title, Detail: detail,
		RequestId: platform.RequestID(r.Context()), CurrentVersion: nil,
	})
}

func writeConflict(w http.ResponseWriter, r *http.Request, conflict store.VersionConflictError) {
	send(w, r, gen.Problem{
		Status: http.StatusConflict, Code: "version_conflict", Title: "Someone else changed this in the meantime", Detail: nil,
		RequestId: platform.RequestID(r.Context()), CurrentVersion: &conflict.Current,
	})
}

func send(w http.ResponseWriter, r *http.Request, problem gen.Problem) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(int(problem.Status))
	if err := json.NewEncoder(w).Encode(problem); err != nil {
		slog.InfoContext(r.Context(), "answer not sent", "error", err)
	}
}

// RefuseCrossSite answers requests that another website tries to send in the name of a user.
func RefuseCrossSite(w http.ResponseWriter, r *http.Request) {
	writeProblem(w, r, http.StatusForbidden, "cross_site", "Requests from other websites are not allowed", nil)
}

func ptr[T any](value T) *T { return &value }
