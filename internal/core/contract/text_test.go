package contract

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTextThatPostgresCannotStore(t *testing.T) {
	for name, test := range map[string]struct {
		query, body string
		want        int
	}{
		"normal text":               {"?search=caf%C3%A9", `{"name":"café","more":[1,null,"x"]}`, http.StatusOK},
		"a backslash and u0000":     {"", `{"name":"\\u0000"}`, http.StatusOK},
		"zero in the address":       {"?search=a%00b", "", http.StatusBadRequest},
		"zero in a name there":      {"?a%00b=1", "", http.StatusBadRequest},
		"half a letter there":       {"?search=%C3", "", http.StatusBadRequest},
		"two halves are no letter":  {"?search=%C3&search=%A9", "", http.StatusBadRequest},
		"zero in a text":            {"", `{"name":"a\u0000b"}`, http.StatusBadRequest},
		"zero in a list in a field": {"", `{"more":{"labels":["a","\u0000"]}}`, http.StatusBadRequest},
		"a whole pair":              {"", `{"name":"\ud83d\ude00"}`, http.StatusOK},
		"the same name twice":       {"", `{"a":1,"a":2}`, http.StatusOK},
		"not JSON":                  {"", `{"name":`, http.StatusOK}, // the handler reports this
		"bytes that are no text":    {"", "{\"name\":\"a\xff\"}", http.StatusBadRequest},
		"half a pair":               {"", `{"name":"\ud800"}`, http.StatusBadRequest},
		"zero in the name of field": {"", `{"\u0000":1}`, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			handler := refuseUnusableText(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got, err := io.ReadAll(r.Body); err != nil || string(got) != test.body {
					t.Errorf("the handler got body %q and error %v", got, err)
				}
			}))
			r := httptest.NewRequest("POST", "/api/v1/x"+test.query, strings.NewReader(test.body))
			r.Header.Set("Content-Type", "application/json; charset=utf-8")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != test.want {
				t.Errorf("got status %d, want %d", w.Code, test.want)
			}
		})
	}
}
