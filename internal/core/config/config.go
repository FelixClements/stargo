// Package config reads settings. Each part of the app has a LoadConfig function that asks for its own.
package config

import (
	"net/netip"
	"net/url"
	"strings"
	"time"
	_ "time/tzdata" // a Windows server does not have the time zones
)

// Config holds the settings of the server itself.
type Config struct {
	// Addr is where the server listens.
	Addr string
	// MetricsAddr serves Prometheus metrics. Empty means off. Never publish this port.
	MetricsAddr string
	// PublicURL is the address in the browser, without a slash at the end.
	PublicURL string
	// TrustedProxies are the networks whose X-Forwarded-For header is believed.
	TrustedProxies []netip.Prefix
	// TimeZone is that of the people who use the app. A date in a file or an email is in it.
	TimeZone *time.Location
}

// Secure reports whether browsers reach the app over HTTPS.
func (c Config) Secure() bool { return strings.HasPrefix(c.PublicURL, "https://") }

func LoadConfig(env *Env) Config {
	config := Config{
		Addr:        env.Optional("ADDR", ":8080"),
		MetricsAddr: env.Optional("METRICS_ADDR", ""),
		PublicURL:   strings.TrimSuffix(env.Required("PUBLIC_URL"), "/"),
	}
	var err error
	// "Local" is a name that only Go knows, and browsers do not.
	if config.TimeZone, err = time.LoadLocation(env.Optional("TIME_ZONE", "UTC")); err != nil || config.TimeZone == time.Local {
		env.Fail("TIME_ZONE", "must be a time zone such as Europe/Amsterdam")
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
