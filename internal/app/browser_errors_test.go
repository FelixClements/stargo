package app_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"example.com/myapp/internal/apptest"
	"example.com/myapp/internal/gen/api"
)

func TestBrowserErrors(t *testing.T) {
	const path = "/api/v1/browser-errors"
	body := func(name, message, stack, page string) string {
		raw, err := json.Marshal(api.BrowserError{Name: name, Message: message, Stack: stack, Page: page})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	app := apptest.New(t)
	const stack = "save /assets/index-a1.js:1:234\n/assets/index-a1.js:1:99"
	right := body("TypeError", "can't access property \"name\", e is undefined", stack, "/t/$teamId/items/$itemId")
	for range 20 {
		app.Visitor.Want(http.StatusNoContent, "POST", path, right, nil)
	}
	app.Visitor.Want(http.StatusTooManyRequests, "POST", path, right, nil)
	somebodyElse := app.Visitor.From("203.0.113.77")
	somebodyElse.Want(http.StatusNoContent, "POST", path, right, nil)

	// Nothing else can come in the log this way.
	for name, wrong := range map[string]string{
		"no kind":          body("no kind", "", "", ""),
		"an email address": body("TypeError", "nora@example.com is not defined", "", ""),
		"another line":     body("TypeError", "x\ny", "", ""),
		"much":             body("TypeError", strings.Repeat("x", 201), "", ""),
		"text as a place":  body("TypeError", "", "my medical file", ""),
		"page with an ID":  body("TypeError", "", "", "/t/0198f7c1-0000"),
	} {
		if got := somebodyElse.Send("POST", path, wrong, nil); got != http.StatusBadRequest {
			t.Errorf("%s: got status %d, want 400", name, got)
		}
	}
}
