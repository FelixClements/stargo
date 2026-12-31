package platform

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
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
		"through IIS":                 {"172.30.0.2:1", "1.1.1.1, 203.0.113.9:50123", "203.0.113.9"},
		"through IIS, IPv6":           {"172.30.0.2:1", "[2001:db8::9]:50123", "2001:db8::9"},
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

func TestReadSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.env")
	content := "\ufeffPUBLIC_URL=https://app.example.com\r\n# SMTP_HOST=mail\n\nSMTP_PASSWORD=\"a=b #c\"\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readSettings(path)
	want := map[string]string{"PUBLIC_URL": "https://app.example.com", "SMTP_PASSWORD": "a=b #c"}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("got %v and error %v, want %v", got, err, want)
	}
	if got, err := readSettings(path + ".missing"); err != nil || len(got) > 0 {
		t.Errorf("missing file: got %v and error %v", got, err)
	}
}

func TestLogFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.log")
	log, err := OpenLogFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { log.file.Close() }()
	log.max = 10
	for _, line := range []string{"first\n", "second\n", "third\n"} {
		if _, err := log.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	for file, want := range map[string]string{path: "third\n", strings.TrimSuffix(path, ".log") + ".old.log": "second\n"} {
		if got, err := os.ReadFile(file); err != nil || string(got) != want {
			t.Errorf("%s: got %q and error %v, want %q", filepath.Base(file), got, err, want)
		}
	}
}
