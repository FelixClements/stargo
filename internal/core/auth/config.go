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
}

// How long people stay signed in. A session that nobody uses for 7 days also ends.
const (
	ssoSession   = 12 * time.Hour
	emailSession = 30 * 24 * time.Hour
)

// LoadConfig refuses combinations that would let strangers in, or nobody.
func LoadConfig(env *config.Env, welcome teams.Welcome, mail mail.Config) Config {
	signIn := env.OneOf("SIGN_IN", "email", "sso", "both")
	settings := Config{
		SSO: signIn != "email", Email: signIn != "sso", SignUp: env.OneOf("SIGN_UP", "invite", "open") == "open", Mail: mail.Host != "",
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
