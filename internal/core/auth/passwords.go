package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// The cost of one guess: 46 MB of memory, twice. OWASP asks for at least half of that. Older
// passwords keep the cost that is stored with them, so these numbers can go up.
const (
	hashMemoryKiB = 46 * 1024
	hashPasses    = 2
	hashBytes     = 32
)

// Each hash needs a lot of memory, so only a few run at the same time. The others wait.
var hashing = make(chan struct{}, 4)

func derive(ctx context.Context, password string, salt []byte, memoryKiB, passes uint32) ([]byte, error) {
	select {
	case hashing <- struct{}{}:
		defer func() { <-hashing }()
		return argon2.IDKey([]byte(password), salt, passes, memoryKiB, 1, hashBytes), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// hashPassword returns the text for the database, in the usual format of argon2.
func hashPassword(ctx context.Context, password string) (string, error) {
	salt := make([]byte, 16)
	rand.Read(salt)
	key, err := derive(ctx, password, salt, hashMemoryKiB, hashPasses)
	return encodeHash(salt, key), err
}

func encodeHash(salt, key []byte) string {
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=1$%s$%s", argon2.Version, hashMemoryKiB, hashPasses,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
}

// noAccount is the hash for an address without an account. No password fits it, but trying one
// takes as long as for a real account.
var noAccount = encodeHash(make([]byte, 16), make([]byte, hashBytes))

// passwordFits tells whether this password belongs to the hash.
func passwordFits(ctx context.Context, password, encoded string) (bool, error) {
	unknown := errors.New("a stored password has an unknown format")
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false, unknown
	}
	var memoryKiB, passes uint32
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=1", &memoryKiB, &passes); err != nil {
		return false, unknown
	}
	salt, saltErr := base64.RawStdEncoding.DecodeString(parts[4])
	want, keyErr := base64.RawStdEncoding.DecodeString(parts[5])
	if saltErr != nil || keyErr != nil || len(want) != hashBytes {
		return false, unknown
	}
	got, err := derive(ctx, password, salt, memoryKiB, passes)
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1, err
}
