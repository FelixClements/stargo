package platform

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestClientIP(t *testing.T) {
	proxies := []netip.Prefix{netip.MustParsePrefix("172.30.0.0/24")}
	for name, test := range map[string]struct{ remote, forwarded, want string }{
		"direct":                      {"203.0.113.9:1", "", "203.0.113.9"},
		"direct with made-up header":  {"203.0.113.9:1", "1.1.1.1", "203.0.113.9"},
		"through proxy":               {"172.30.0.2:1", "203.0.113.9", "203.0.113.9"},
		"through proxy, made-up part": {"172.30.0.2:1", "1.1.1.1, 203.0.113.9", "203.0.113.9"},
		"through two proxies":         {"172.30.0.2:1", "203.0.113.9, 172.30.0.3", "203.0.113.9"},
		"unreadable header":           {"172.30.0.2:1", "unknown", "172.30.0.2"},
	} {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = test.remote
			r.Header.Set("X-Forwarded-For", test.forwarded)
			if got := ClientIP(r, proxies).String(); got != test.want {
				t.Errorf("got %s, want %s", got, test.want)
			}
		})
	}
}

func TestLimitPerIP(t *testing.T) {
	handler := LimitPerIP(2, nil, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	status := func(remote string) int {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code
	}
	for i, want := range []int{200, 200, 429} {
		if got := status("203.0.113.9:1"); got != want {
			t.Errorf("request %d: got status %d, want %d", i+1, got, want)
		}
	}
	if got := status("203.0.113.10:1"); got != 200 {
		t.Errorf("another address: got status %d, want 200", got)
	}
}

func TestSettings(t *testing.T) {
	settings := map[string]string{"PUBLIC_URL": "http://app.example.com", "SMTP_HOST": "mail", "SMTP_PASSWORD": "change-me", "TRUSTED_PROXIES": "10.0.0.1"}
	env := &Env{lookup: func(name string) string { return settings[name] }}
	LoadConfig(env)
	problems := env.Err().Error()
	for _, name := range []string{"PUBLIC_URL", "SMTP_PASSWORD", "SMTP_FROM", "TRUSTED_PROXIES"} {
		if !strings.Contains(problems, name) {
			t.Errorf("no problem reported for %s in: %s", name, problems)
		}
	}
}
