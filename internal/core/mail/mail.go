// Package mail sends email. Use it only inside a background job. Only an alert does without one.
package mail

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	netmail "net/mail"
	"strconv"
	"strings"
	"time"
	"unicode"

	gomail "github.com/wneessen/go-mail"

	"example.com/myapp/internal/core/config"
)

type Config struct {
	Host, User, Password, From string

	Port int
	// TLS is "starttls", "implicit" or "none". Use "none" only for a mail catcher.
	TLS string
}

func LoadConfig(env *config.Env) Config {
	settings := Config{Host: env.Optional("SMTP_HOST", "")}
	if settings.Host == "" {
		return settings
	}
	port, err := strconv.ParseUint(env.Optional("SMTP_PORT", "587"), 10, 16)
	if err != nil {
		env.Fail("SMTP_PORT", "is not the number of a port")
	}
	settings.Port = int(port)
	settings.User = env.Optional("SMTP_USER", "")
	settings.Password = env.Optional("SMTP_PASSWORD", "")
	settings.From = env.Required("SMTP_FROM")
	settings.TLS = env.OneOf("SMTP_TLS", "starttls", "implicit", "none")
	if _, err := netmail.ParseAddress(settings.From); settings.From != "" && err != nil {
		env.Fail("SMTP_FROM", "is not a valid email address")
	}
	return settings
}

// Mailer sends plain text emails. Use it only inside a background job, so that
// a slow or broken mail server is retried and never blocks a request.
type Mailer struct {
	config    Config
	publicURL string
}

func New(config Config, publicURL string) *Mailer { return &Mailer{config, publicURL} }

// Message is one email. Every email of the app has the same layout.
type Message struct {
	Subject Line
	Text    []Line // one paragraph each
	Link    string // starts with the address of the app
}

// Line is text of the app itself. Make it with Text when it contains something that a user typed.
type Line string

// Text fills in values, such as the name of a person. Mail programs turn text such as
// www.example.com into a link, so everything that can make one becomes a space. Without this,
// somebody could let the app send their own link to a stranger, in the name of the app.
func Text(format string, values ...string) Line {
	harmless := make([]any, len(values))
	for i, value := range values {
		value = strings.Map(func(r rune) rune {
			if unicode.In(r, unicode.L, unicode.M, unicode.N) || strings.ContainsRune("-'’&()%+,!?€$", r) {
				return r
			}
			return ' '
		}, value)
		harmless[i] = strings.Join(strings.Fields(value), " ")
	}
	return Line(fmt.Sprintf(format, harmless...))
}

func (m Message) body(sender string) string {
	var body strings.Builder
	for _, line := range m.Text {
		body.WriteString(string(line) + "\n\n")
	}
	if m.Link != "" {
		body.WriteString(m.Link + "\n\n")
	}
	// Mail programs recognise a signature by the two dashes and the space.
	body.WriteString("-- \nSent by " + sender + "\n")
	return body.String()
}

func (m *Mailer) Send(ctx context.Context, to string, content Message) error {
	if m.config.Host == "" {
		slog.WarnContext(ctx, "email not sent: SMTP_HOST is not set")
		return nil
	}
	message, err := m.message(to, content)
	if err != nil {
		return err
	}
	client, err := gomail.NewClient(m.config.Host, m.config.options()...)
	if err != nil {
		return fmt.Errorf("mail settings: %w", err)
	}
	return client.DialAndSendWithContext(ctx, message)
}

// message makes line breaks harmless, so user input cannot add headers.
func (m *Mailer) message(to string, content Message) (*gomail.Msg, error) {
	message := gomail.NewMsg(gomail.WithNoDefaultUserAgent())
	if err := message.From(m.config.From); err != nil {
		return nil, fmt.Errorf("sender address: %w", err)
	}
	if err := message.To(to); err != nil {
		return nil, fmt.Errorf("recipient address: %w", err)
	}
	// Without this, the name of the server is in every email.
	_, domain, _ := strings.Cut(message.GetFrom()[0].Address, "@")
	message.SetMessageIDWithValue(rand.Text() + "@" + domain)
	message.Subject(string(content.Subject))
	message.SetBodyString(gomail.TypeTextPlain, content.body(m.publicURL))
	return message, nil
}

func (c Config) options() []gomail.Option {
	options := []gomail.Option{gomail.WithPort(c.Port), gomail.WithTimeout(30 * time.Second), gomail.WithHELO("localhost")}
	switch c.TLS {
	case "implicit":
		options = append(options, gomail.WithSSL())
	case "none":
		options = append(options, gomail.WithTLSPolicy(gomail.NoTLS))
	default:
		options = append(options, gomail.WithTLSPolicy(gomail.TLSMandatory))
	}
	if c.User != "" {
		// It picks the safest way that the server knows, and sends no readable password without TLS.
		options = append(options, gomail.WithSMTPAuth(gomail.SMTPAuthAutoDiscover),
			gomail.WithUsername(c.User), gomail.WithPassword(c.Password))
	}
	return options
}
