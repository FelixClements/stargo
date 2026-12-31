package web

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestWhatTheBrowserKeeps(t *testing.T) {
	files := fstest.MapFS{"dist/index.html": {Data: []byte("page")}, "dist/assets/a-1.js": {Data: []byte("code")}, "dist/icon.svg": {Data: []byte("icon")}}
	for path, want := range map[string]struct{ body, cache string }{
		"/": {"page", "no-store"}, "/account": {"page", "no-store"}, "/index.html": {"page", "no-store"},
		"/assets/a-1.js": {"code", "public, max-age=31536000, immutable"}, "/assets/old.js": {"404", ""}, "/icon.svg": {"icon", ""},
	} {
		w := httptest.NewRecorder()
		handler(files).ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if got := w.Header().Get("Cache-Control"); got != want.cache || !strings.Contains(w.Body.String(), want.body) {
			t.Errorf("%s: got %q with cache %q, want %q with %q", path, w.Body, got, want.body, want.cache)
		}
	}
}
