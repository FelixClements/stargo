package server

import (
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"time"
)

// Download makes the answer a file to save. Nothing in it can run as a part of the app, whatever it is.
func Download(w http.ResponseWriter, name, kind string) {
	header := w.Header()
	header.Set("Content-Type", kind)
	header.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
	AllowTime(w)
}

// AllowTime gives a file ten minutes to come in or go out. Other requests have less.
func AllowTime(w http.ResponseWriter) {
	control, until := http.NewResponseController(w), time.Now().Add(10*time.Minute)
	if err := errors.Join(control.SetReadDeadline(until), control.SetWriteDeadline(until)); err != nil {
		slog.Debug("no more time for a file", "error", err) // as in a test without a connection
	}
}
