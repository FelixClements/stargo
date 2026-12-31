package auth

import (
	"strings"
	"time"

	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/mail"
	"example.com/myapp/internal/core/teams"
)

// Config says who may come in, and how.
type Config struct {
	SSO, Email bool
	SignUp     bool // everybody may make an account with an email address
	Mail       bool // the app can send email

	// The provider of single sign-on.
	Issuer, ClientID, ClientSecret string
	Scopes                         []string
	// Users whose claim AdminClaim contains AdminValue are administrators.
	AdminClaim, AdminValue string

	SSOSession, EmailSession time.Duration
}

// LoadConfig refuses combinations that would let strangers in, or nobody.
func LoadConfig(env *config.Env, welcome teams.Welcome, mail mail.Config) Config {
	signIn := env.OneOf("SIGN_IN", "email", "sso", "both")
	settings := Config{
		SSO: signIn != "email", Email: signIn != "sso", SignUp: env.OneOf("SIGN_UP", "invite", "open") == "open", Mail: mail.Host != "",
		SSOSession: lifetime(env, 12*time.Hour), EmailSession: lifetime(env, 30*24*time.Hour),
	}
	if settings.SSO {
		settings.Issuer, settings.ClientID, settings.ClientSecret = env.Required("OIDC_ISSUER"), env.Required("OIDC_CLIENT_ID"), env.Required("OIDC_CLIENT_SECRET")
		settings.Scopes = strings.Fields(env.Optional("OIDC_SCOPES", "openid profile email"))
		settings.AdminClaim, settings.AdminValue = env.Optional("OIDC_ADMIN_CLAIM", "groups"), env.Optional("OIDC_ADMIN_VALUE", "")
	}
	if settings.Email && !settings.Mail {
		env.Fail("SMTP_HOST", "is not set, and signing in by email needs it (SIGN_IN is "+signIn+")")
	}
	if settings.Email && settings.SignUp && welcome.Shared() {
		env.Fail("SIGN_UP", "cannot be open when NEW_USERS is shared-team: every stranger would see the data of that team")
	}
	return settings
}

func lifetime(env *config.Env, standard time.Duration) time.Duration {
	chosen := env.Optional("SESSION_LIFETIME", "")
	if chosen == "" {
		return standard
	}
	lifetime, err := time.ParseDuration(chosen)
	if err != nil || lifetime < time.Minute {
		env.Fail("SESSION_LIFETIME", "must be a duration of at least 1m, such as 12h")
	}
	return lifetime
}
