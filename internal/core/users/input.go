package users

import (
	"net/mail"
	"strings"
	"unicode"

	"example.com/myapp/internal/core/problem"
)

// CleanEmail returns an address in the one form that the app keeps. Only plain letters: other
// alphabets have letters that look the same, or that become the same in small letters.
func CleanEmail(typed string) (string, error) {
	typed = strings.TrimSpace(typed)
	email := strings.ToLower(typed)
	parsed, err := mail.ParseAddress(email)
	_, domain, _ := strings.Cut(email, "@")
	if err != nil || parsed.Address != email || len(email) > 254 || !strings.Contains(domain, ".") || strings.ContainsFunc(typed, isUnusual) {
		return "", problem.Invalid("This is not a complete email address. It looks like name@example.com.")
	}
	return email, nil
}

func isUnusual(r rune) bool { return r <= ' ' || r > '~' || strings.ContainsRune(`"(),:;<>[\]`, r) }

// isControl is true for signs that nobody sees, and that can change how the text around them looks.
func isControl(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) }

// withoutControls is for text of a sign-in service, which cannot be refused.
func withoutControls(text string) string {
	return strings.Map(func(r rune) rune {
		if isControl(r) {
			return -1
		}
		return r
	}, text)
}

// CleanName returns the name of a person or a team, on one line.
func CleanName(typed string) (string, error) {
	name := strings.Join(strings.Fields(typed), " ")
	if name == "" {
		return "", problem.Invalid("Fill in a name.")
	}
	if strings.ContainsFunc(name, isControl) {
		return "", problem.Invalid("This name contains a sign that nobody can see. Type the name again.")
	}
	return name, nil
}
