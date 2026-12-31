package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/users"
)

// createSession returns the secret for the cookie. The database keeps only its hash.
func createSession(ctx context.Context, tx db.Tx, userID uuid.UUID, lifetime time.Duration) (string, error) {
	secret := make([]byte, 32)
	rand.Read(secret)
	token := base64.RawURLEncoding.EncodeToString(secret)
	created := db.Now()
	err := queries.New(tx).CreateSession(ctx, queries.CreateSessionParams{
		TokenHash: hashToken(token), UserID: userID, CreatedAt: created, ExpiresAt: created.Add(lifetime),
	})
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	return token, nil
}

// sessionUser returns the user of a session that has not expired, or ErrNotFound.
func sessionUser(ctx context.Context, tx db.Tx, token string) (users.Actor, error) {
	user, err := queries.New(tx).GetSessionUser(ctx, queries.GetSessionUserParams{TokenHash: hashToken(token), Now: db.Now()})
	return users.FromRow(user), db.Found(err, "get session")
}

func deleteSession(ctx context.Context, tx db.Tx, token string) error {
	return queries.New(tx).DeleteSession(ctx, hashToken(token))
}

// DeleteUserSessions signs a user out everywhere.
func DeleteUserSessions(ctx context.Context, tx db.Tx, userID uuid.UUID) (int64, error) {
	return queries.New(tx).DeleteUserSessions(ctx, userID)
}

func deleteExpiredSessions(ctx context.Context, tx db.Tx) (int64, error) {
	return queries.New(tx).DeleteExpiredSessions(ctx, db.Now())
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
