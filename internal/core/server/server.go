// Package server has the parts of the web server that are the same for every request:
// the request ID, the log, security headers, and the address of the visitor.
package server

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

type requestIDKey struct{}

type visitorKey struct{}

// RequestID returns the ID that also appears in the log and in error answers.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// VisitorIP returns the address of the person who sent the request.
func VisitorIP(ctx context.Context) netip.Addr {
	ip, _ := ctx.Value(visitorKey{}).(netip.Addr)
	return ip
}

var requestSeconds = promauto.NewHistogramVec(prometheus.HistogramOpts{
	Name: "http_request_duration_seconds",
	Help: "Time to answer HTTP requests.",
}, []string{"method", "status"})

// Observe gives each request an ID, then logs and measures it. It calls failed when the app itself is
// the reason that a request fails.
func Observe(proxies []netip.Prefix, failed func(), next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id, ip := uuid.NewString(), ClientIP(r, proxies)
		w.Header().Set("X-Request-Id", id)
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r.WithContext(context.WithValue(context.WithValue(r.Context(), requestIDKey{}, id), visitorKey{}, ip)))

		elapsed := time.Since(start)
		requestSeconds.WithLabelValues(method(r), strconv.Itoa(recorder.status)).Observe(elapsed.Seconds())
		level := slog.LevelInfo
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			level = slog.LevelDebug
		}
		// The query is left out on purpose: it can contain sign-in codes.
		slog.Log(r.Context(), level, "request", "request_id", id, "method", r.Method, "path", r.URL.Path,
			"status", recorder.status, "ms", elapsed.Milliseconds(), "ip", ip.String())
		if recorder.status >= http.StatusInternalServerError {
			failed()
		}
	})
}

// method limits the metric to known methods, because a client can send any text.
func method(r *http.Request) string {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return r.Method
	}
	return "other"
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// SecurityHeaders sets headers that limit what a page can load and who can embed it.
func SecurityHeaders(secure bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; object-src 'none'; "+
			"base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "same-origin")
		header.Set("Cross-Origin-Opener-Policy", "same-origin")
		header.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=()")
		if secure {
			header.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

// ClientIP returns the address of the person using the app. X-Forwarded-For is
// read from right to left, and only as far as trusted proxies wrote it. Anything
// further left can be made up by the client.
func ClientIP(r *http.Request, proxies []netip.Prefix) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, _ := netip.ParseAddr(host)
	ip = ip.Unmap()
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0 && isTrusted(ip, proxies); i-- {
		hop := strings.TrimSpace(hops[i])
		// IIS adds the port of the visitor to the address.
		if withPort, err := netip.ParseAddrPort(hop); err == nil {
			hop = withPort.Addr().String()
		}
		previous, err := netip.ParseAddr(hop)
		if err != nil {
			break
		}
		ip = previous.Unmap()
	}
	return ip
}

func isTrusted(ip netip.Addr, proxies []netip.Prefix) bool {
	for _, prefix := range proxies {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

// Network returns what limits count as one visitor. Somebody with IPv6 has a whole /64 network
// of addresses, so all of those are one visitor.
func Network(ip netip.Addr) string { return network(ip, 64) }

// Site is for limits about one account. One connection to the internet can have many /64
// networks, and somebody could use all of those together against the account. Together they are
// never more than a /48 network.
func Site(ip netip.Addr) string { return network(ip, 48) }

func network(ip netip.Addr, bits int) string {
	if ip.Is6() {
		return netip.PrefixFrom(ip.WithZone(""), bits).Masked().String()
	}
	return ip.String()
}
