package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The address of a request comes in the log. That of somebody who comes back from a sign-in service can be long.
func TestLengthOfAnAddress(t *testing.T) {
	app := httptest.NewUnstartedServer(nil)
	app.Config = newServer("", http.NotFoundHandler())
	app.Start()
	defer app.Close()
	for length, want := range map[int]int{12_000: http.StatusNotFound, 40_000: http.StatusRequestHeaderFieldsTooLarge} {
		answer, err := app.Client().Get(app.URL + "/?code=" + strings.Repeat("a", length))
		if err != nil {
			t.Fatal(err)
		}
		answer.Body.Close()
		if answer.StatusCode != want {
			t.Errorf("with %d letters: got status %d, want %d", length, answer.StatusCode, want)
		}
	}
}
