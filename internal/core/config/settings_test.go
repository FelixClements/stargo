package config_test

import (
	"strings"
	"testing"

	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/mail"
)

func TestSettings(t *testing.T) {
	for name, value := range map[string]string{"PUBLIC_URL": "http://app.example.com", "SMTP_HOST": "mail", "SMTP_PASSWORD": "change-me", "SMTP_FROM": "", "TRUSTED_PROXIES": "10.0.0.1"} {
		t.Setenv(name, value)
	}
	env := config.NewEnv()
	config.LoadConfig(env)
	mail.LoadConfig(env)
	problems := env.Err().Error()
	for _, name := range []string{"PUBLIC_URL", "SMTP_PASSWORD", "SMTP_FROM", "TRUSTED_PROXIES"} {
		if !strings.Contains(problems, name) {
			t.Errorf("no problem reported for %s in: %s", name, problems)
		}
	}
}
