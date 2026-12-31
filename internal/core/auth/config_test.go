package auth

import (
	"strings"
	"testing"
	"time"

	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/mail"
	"example.com/myapp/internal/core/teams"
)

func TestLoadConfig(t *testing.T) {
	const provider = "OIDC_ISSUER=https://id.example.com OIDC_CLIENT_ID=a OIDC_CLIENT_SECRET=b"
	for name, test := range map[string]struct{ settings, problem string }{
		"nothing chosen":               {"SMTP_HOST=mail", ""},
		"email without a mail server":  {"SIGN_IN=email", "SMTP_HOST is not set"},
		"both without a mail server":   {"SIGN_IN=both " + provider, "SMTP_HOST is not set"},
		"both without a provider":      {"SIGN_IN=both SMTP_HOST=mail", "OIDC_ISSUER is not set"},
		"sso without a provider":       {"SIGN_IN=sso", "OIDC_CLIENT_SECRET is not set"},
		"sso":                          {"SIGN_IN=sso " + provider, ""},
		"everybody in one team":        {"SMTP_HOST=mail SIGN_UP=open NEW_USERS=shared-team", "SIGN_UP cannot be open"},
		"everybody in one team, both":  {"SMTP_HOST=mail SIGN_IN=both SIGN_UP=open NEW_USERS=shared-team " + provider, "SIGN_UP cannot be open"},
		"the provider decides":         {"SIGN_IN=sso SIGN_UP=open NEW_USERS=shared-team " + provider, ""},
		"invited people in one team":   {"SMTP_HOST=mail NEW_USERS=shared-team", ""},
		"a method that does not exist": {"SMTP_HOST=mail SIGN_IN=none", "SIGN_IN must be one of: email, sso, both"},
		"a typing mistake":             {"SMTP_HOST=mail SIGN_UP=opne", "SIGN_UP must be one of: invite, open"},
		"a very short session":         {"SMTP_HOST=mail SESSION_LIFETIME=1s", "SESSION_LIFETIME must be"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("SMTP_FROM", "app@example.com")
			for setting := range strings.FieldsSeq(test.settings) {
				key, value, _ := strings.Cut(setting, "=")
				t.Setenv(key, value)
			}
			env := config.NewEnv()
			got := LoadConfig(env, teams.LoadConfig(env), mail.LoadConfig(env))
			err := env.Err()
			if (err == nil) != (test.problem == "") || err != nil && !strings.Contains(err.Error(), test.problem) {
				t.Errorf("got error %v, want one about %q", err, test.problem)
			}
			if name == "nothing chosen" && (!got.Email || got.SSO || got.SignUp || got.EmailSession != 30*24*time.Hour || got.SSOSession != 12*time.Hour) {
				t.Errorf("got %+v, want only email, by invitation", got)
			}
		})
	}
}
