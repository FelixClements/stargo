package mail

import (
	"strings"
	"testing"
)

func TestTextOfUsersBecomesNoLink(t *testing.T) {
	for typed, want := range map[string]string{
		"Jansen & Co (NL)":             "Jansen & Co (NL)",
		"Zoë O'Neil-Ødegård":           "Zoë O'Neil-Ødegård",
		"https://evil.example/a?b=c":   "https evil example a?b c",
		"Free money: www.evil.example": "Free money www evil example",
		"evil。example":                 "evil example",
		"me@evil.example":              "me evil example",
		"Team\r\nBcc: a@evil.example":  "Team Bcc a evil example",
		"<a href=\"x\">click</a>":      "a href x click a",
		"100%s":                        "100%s",
	} {
		if got := Text("Join %s", typed); string(got) != "Join "+want {
			t.Errorf("Text(%q) = %q, want %q", typed, got, "Join "+want)
		}
	}
}

func TestLayout(t *testing.T) {
	got := Message{Subject: "Hello", Text: []Line{"One.", "Two."}, Link: "https://app.example.com/x"}.body("https://app.example.com")
	if want := "One.\n\nTwo.\n\nhttps://app.example.com/x\n\n-- \nSent by https://app.example.com\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSubjectAddsNoHeader(t *testing.T) {
	mailer := New(Config{From: "App <app@example.com>"}, "https://app.example.com")
	message, err := mailer.message("a@example.com", Message{Subject: "a\r\nBcc: b@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	var sent strings.Builder
	if _, err := message.WriteTo(&sent); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sent.String(), "\nBcc:") || !strings.Contains(sent.String(), "\nSubject: =?UTF-8?q?a=0D=0ABcc:") {
		t.Errorf("a subject can add a header: %s", sent.String())
	}
}
