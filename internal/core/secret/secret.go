// Package secret makes the values that open something: a session, or a link in an email.
package secret

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

// New returns 256 random bits as text, and the hash. Only the hash goes in the database, so
// a stolen copy of the database opens nothing.
func New() (text string, hash []byte) {
	random := make([]byte, 32)
	rand.Read(random)
	text = base64.RawURLEncoding.EncodeToString(random)
	return text, Hash(text)
}

func Hash(text string) []byte {
	sum := sha256.Sum256([]byte(text))
	return sum[:]
}
