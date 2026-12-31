package apptest

import (
	"bufio"
	"fmt"
	"io"
	"mime/quotedprintable"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"example.com/myapp/internal/core/mail"
)

// Mailbox is a small mail server that keeps every email.
type Mailbox struct {
	t      *testing.T
	config mail.Config

	mu       sync.Mutex
	messages []Email
}

// Email is one email. The body is readable text.
type Email struct{ To, Header, Body string }

func newMailbox(t *testing.T) *Mailbox {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	host, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	box := &Mailbox{t: t, config: mail.Config{Host: host, Port: port, From: "app@example.com", TLS: "none"}}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return // the test is over
			}
			go box.receive(conn)
		}
	}()
	return box
}

func (box *Mailbox) receive(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	fmt.Fprintf(conn, "220 test\r\n")
	var email Email
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		switch command := strings.ToUpper(line); {
		case strings.HasPrefix(command, "RCPT TO:"):
			email.To = strings.Trim(strings.TrimSpace(line[len("RCPT TO:"):]), "<>")
			fmt.Fprintf(conn, "250 ok\r\n")
		case strings.HasPrefix(command, "DATA"):
			fmt.Fprintf(conn, "354 go on\r\n")
			var content strings.Builder
			for {
				line, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				if line == ".\r\n" {
					break
				}
				content.WriteString(strings.TrimPrefix(line, "."))
			}
			header, body, _ := strings.Cut(content.String(), "\r\n\r\n")
			readable, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(body)))
			if err != nil {
				return
			}
			email.Header, email.Body = header, strings.ReplaceAll(string(readable), "\r\n", "\n")
			box.mu.Lock()
			box.messages = append(box.messages, email)
			box.mu.Unlock()
			fmt.Fprintf(conn, "250 ok\r\n")
		case strings.HasPrefix(command, "QUIT"):
			fmt.Fprintf(conn, "221 bye\r\n")
			return
		default:
			fmt.Fprintf(conn, "250 ok\r\n")
		}
	}
}

// To returns the emails to an address, the oldest first.
func (box *Mailbox) To(address string) []Email {
	box.mu.Lock()
	defer box.mu.Unlock()
	var found []Email
	for _, email := range box.messages {
		if email.To == address {
			found = append(found, email)
		}
	}
	return found
}

// Wait returns the email number n to an address, counted from 1, as soon as it is there.
func (box *Mailbox) Wait(address string, n int) Email {
	box.t.Helper()
	for range 400 {
		if found := box.To(address); len(found) >= n {
			return found[n-1]
		}
		time.Sleep(50 * time.Millisecond)
	}
	box.t.Fatalf("%s got %d emails, want %d", address, len(box.To(address)), n)
	return Email{}
}

// Token returns the secret in the link of an email.
func (e Email) Token() string {
	_, token, _ := strings.Cut(e.Body, "#")
	token, _, _ = strings.Cut(token, "\n")
	return token
}
