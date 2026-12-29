package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/store/gen"
)

// CreateSession returns the secret for the cookie. The database keeps only its hash.
func (s *Store) CreateSession(ctx context.Context, userID uuid.UUID, lifetime time.Duration) (string, error) {
	secret := make([]byte, 32)
	rand.Read(secret)
	token := base64.RawURLEncoding.EncodeToString(secret)
	created := now()
	err := s.q.CreateSession(ctx, gen.CreateSessionParams{
		TokenHash: hashToken(token), UserID: userID, CreatedAt: created, ExpiresAt: created.Add(lifetime),
	})
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	return token, nil
}

// SessionUser returns the user of a session that has not expired, or ErrNotFound.
func (s *Store) SessionUser(ctx context.Context, token string) (Actor, error) {
	user, err := s.q.GetSessionUser(ctx, gen.GetSessionUserParams{TokenHash: hashToken(token), Now: now()})
	if isNoRows(err) {
		return Actor{}, ErrNotFound
	}
	if err != nil {
		return Actor{}, fmt.Errorf("get session: %w", err)
	}
	return actor(user), nil
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	return s.q.DeleteSession(ctx, hashToken(token))
}

// DeleteUserSessions signs a user out everywhere.
func (s *Store) DeleteUserSessions(ctx context.Context, userID uuid.UUID) (int64, error) {
	return s.q.DeleteUserSessions(ctx, userID)
}

func (s *Store) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	return s.q.DeleteExpiredSessions(ctx, now())
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
