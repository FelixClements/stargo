package server

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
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

func TestNetwork(t *testing.T) {
	for ip, want := range map[string]string{
		"203.0.113.9": "203.0.113.9", "2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64", "2001:db8:1:2::1": "2001:db8:1:2::/64", "2001:db8:1:3::1": "2001:db8:1:3::/64",
	} {
		if got := Network(netip.MustParseAddr(ip)); got != want {
			t.Errorf("Network(%s) = %s, want %s", ip, got, want)
		}
	}
	for ip, want := range map[string]string{"203.0.113.9": "203.0.113.9", "2001:db8:1:2::1": "2001:db8:1::/48", "2001:db8:1:ffff::1": "2001:db8:1::/48"} {
		if got := Site(netip.MustParseAddr(ip)); got != want {
			t.Errorf("Site(%s) = %s, want %s", ip, got, want)
		}
	}
}

func TestOnlyFailuresOfTheAppCount(t *testing.T) {
	for status, want := range map[int]int{http.StatusOK: 0, http.StatusNotFound: 0, http.StatusInternalServerError: 1, http.StatusServiceUnavailable: 1} {
		failed := 0
		handler := Observe(nil, func() { failed++ }, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
		if failed != want {
			t.Errorf("status %d counts %d times, want %d", status, failed, want)
		}
	}
}
