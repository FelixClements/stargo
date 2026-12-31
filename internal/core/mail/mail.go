// Package mail sends email. Use it only inside a background job.
package mail

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"net/smtp"
	"strings"
	"time"
	"unicode"

	"example.com/myapp/internal/core/config"
)

type Config struct {
	Host, Port, User, Password, From string
	// TLS is "starttls", "implicit" or "none". Use "none" only for a mail catcher.
	TLS string
}

func LoadConfig(env *config.Env) Config {
	settings := Config{Host: env.Optional("SMTP_HOST", "")}
	if settings.Host == "" {
		return settings
	}
	settings.Port = env.Optional("SMTP_PORT", "587")
	settings.User = env.Optional("SMTP_USER", "")
	settings.Password = env.Optional("SMTP_PASSWORD", "")
	settings.From = env.Required("SMTP_FROM")
	settings.TLS = env.Optional("SMTP_TLS", "starttls")
	if settings.TLS != "starttls" && settings.TLS != "implicit" && settings.TLS != "none" {
		env.Fail("SMTP_TLS", "must be starttls, implicit or none")
	}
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
	recipient, err := netmail.ParseAddress(to)
	if err != nil {
		return fmt.Errorf("recipient address: %w", err)
	}
	sender, err := netmail.ParseAddress(m.config.From)
	if err != nil {
		return fmt.Errorf("sender address: %w", err)
	}

	client, err := m.connect(ctx)
	if err != nil {
		return fmt.Errorf("connect to mail server: %w", err)
	}
	defer client.Close()
	if err := client.Mail(sender.Address); err != nil {
		return fmt.Errorf("mail server refused sender: %w", err)
	}
	if err := client.Rcpt(recipient.Address); err != nil {
		return fmt.Errorf("mail server refused recipient: %w", err)
	}
	message, err := client.Data()
	if err != nil {
		return fmt.Errorf("start message: %w", err)
	}
	// Address.String and QEncoding also make line breaks harmless, so user input cannot add headers.
	fmt.Fprintf(message, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\n"+
		"Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n",
		sender, recipient, mime.QEncoding.Encode("utf-8", oneLine(string(content.Subject))), time.Now().UTC().Format(time.RFC1123Z))
	text := quotedprintable.NewWriter(message)
	if _, err := text.Write([]byte(content.body(m.publicURL))); err != nil {
		return fmt.Errorf("write message: %w", err)
	}
	if err := text.Close(); err != nil {
		return fmt.Errorf("write message: %w", err)
	}
	if err := message.Close(); err != nil {
		return fmt.Errorf("mail server refused message: %w", err)
	}
	return client.Quit()
}

func (m *Mailer) connect(ctx context.Context) (*smtp.Client, error) {
	address := net.JoinHostPort(m.config.Host, m.config.Port)
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	if err := conn.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		return nil, err
	}
	tlsConfig := &tls.Config{ServerName: m.config.Host, MinVersion: tls.VersionTLS12}
	if m.config.TLS == "implicit" {
		conn = tls.Client(conn, tlsConfig)
	}
	client, err := smtp.NewClient(conn, m.config.Host)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if m.config.TLS == "starttls" {
		if err := client.StartTLS(tlsConfig); err != nil {
			client.Close()
			return nil, err
		}
	}
	if m.config.User != "" {
		if err := client.Auth(smtp.PlainAuth("", m.config.User, m.config.Password, m.config.Host)); err != nil {
			client.Close()
			return nil, err
		}
	}
	return client, nil
}

func oneLine(s string) string { return strings.NewReplacer("\r", " ", "\n", " ").Replace(s) }
