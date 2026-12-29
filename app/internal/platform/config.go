package platform

import (
	"net/netip"
	"net/url"
	"strings"
)

// Config holds the settings that do not depend on the database or the way of signing in.
type Config struct {
	// Addr is where the server listens.
	Addr string
	// MetricsAddr serves Prometheus metrics. Empty means off. Never publish this port.
	MetricsAddr string
	// PublicURL is the address in the browser, without a slash at the end.
	PublicURL string
	// TrustedProxies are the networks whose X-Forwarded-For header is believed.
	TrustedProxies []netip.Prefix
	Mail           MailConfig
}

// Secure reports whether browsers reach the app over HTTPS.
func (c Config) Secure() bool { return strings.HasPrefix(c.PublicURL, "https://") }

func LoadConfig(env *Env) Config {
	config := Config{
		Addr:        env.Optional("ADDR", ":8080"),
		MetricsAddr: env.Optional("METRICS_ADDR", ""),
		PublicURL:   strings.TrimSuffix(env.Required("PUBLIC_URL"), "/"),
		Mail:        loadMailConfig(env),
	}
	if u, err := url.Parse(config.PublicURL); err != nil || u.Host == "" || u.Path != "" {
		env.Fail("PUBLIC_URL", "must look like https://app.example.com")
	} else if u.Scheme != "https" && u.Hostname() != "localhost" {
		env.Fail("PUBLIC_URL", "must start with https:// (http is only allowed for localhost)")
	}
	for part := range strings.FieldsFuncSeq(env.Optional("TRUSTED_PROXIES", ""), func(r rune) bool { return r == ',' || r == ' ' }) {
		prefix, err := netip.ParsePrefix(part)
		if err != nil {
			env.Fail("TRUSTED_PROXIES", "must be a list of networks such as 172.30.0.0/24")
			continue
		}
		config.TrustedProxies = append(config.TrustedProxies, prefix)
	}
	return config
}
