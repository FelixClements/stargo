package users

import "testing"

func TestCleanEmail(t *testing.T) {
	for typed, want := range map[string]string{
		"  Anna.Smith+work@Example.COM ": "anna.smith+work@example.com", "a@b.co": "a@b.co",
		"": "", "anna": "", "anna@": "", "@example.com": "", "anna@localhost": "", "a b@example.com": "", "a@b@example.com": "",
		"Anna <anna@example.com>": "", `"a b"@example.com`: "", "anna@example.com\r\nBcc: x@example.com": "", "a@example.com,b@example.com": "",
		"anna@[127.0.0.1]": "",
		// The first letter of this address is the sign for degrees Kelvin, which becomes a normal k.
		"\u212aim@example.com": "", "ann\u0430@example.com": "",
	} {
		got, err := CleanEmail(typed)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("CleanEmail(%q) = %q and error %v, want %q", typed, got, err, want)
		}
	}
}

func TestCleanName(t *testing.T) {
	for typed, want := range map[string]string{" Anna \n Smith ": "Anna Smith", " \t": "", "": "", "Anna\x00": "", "Anna\x1b[31m": "", "Anna\u202eymmA": "", "Zoë 👩\u200d🌾": "Zoë 👩\u200d🌾"} {
		if got, err := CleanName(typed); got != want || (err == nil) != (want != "") {
			t.Errorf("CleanName(%q) = %q and error %v, want %q", typed, got, err, want)
		}
	}
}
