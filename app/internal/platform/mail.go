package platform

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

type MailConfig struct {
	Host, Port, User, Password, From string
	// TLS is "starttls", "implicit" or "none". Use "none" only for a mail catcher.
	TLS string
}

func loadMailConfig(env *Env) MailConfig {
	config := MailConfig{Host: env.Optional("SMTP_HOST", "")}
	if config.Host == "" {
		return config
	}
	config.Port = env.Optional("SMTP_PORT", "587")
	config.User = env.Optional("SMTP_USER", "")
	config.Password = env.Optional("SMTP_PASSWORD", "")
	config.From = env.Required("SMTP_FROM")
	config.TLS = env.Optional("SMTP_TLS", "starttls")
	if config.TLS != "starttls" && config.TLS != "implicit" && config.TLS != "none" {
		env.Fail("SMTP_TLS", "must be starttls, implicit or none")
	}
	if _, err := mail.ParseAddress(config.From); config.From != "" && err != nil {
		env.Fail("SMTP_FROM", "is not a valid email address")
	}
	return config
}

// Mailer sends plain text emails. Use it only inside a background job, so that
// a slow or broken mail server is retried and never blocks a request.
type Mailer struct{ config MailConfig }

func NewMailer(config MailConfig) *Mailer { return &Mailer{config} }

func (m *Mailer) Send(ctx context.Context, to, subject, body string) error {
	if m.config.Host == "" {
		slog.WarnContext(ctx, "email not sent: SMTP_HOST is not set", "subject", subject)
		return nil
	}
	recipient, err := mail.ParseAddress(to)
	if err != nil {
		return fmt.Errorf("recipient address: %w", err)
	}
	sender, err := mail.ParseAddress(m.config.From)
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
		sender, recipient, mime.QEncoding.Encode("utf-8", oneLine(subject)), time.Now().UTC().Format(time.RFC1123Z))
	text := quotedprintable.NewWriter(message)
	if _, err := text.Write([]byte(body)); err != nil {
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
