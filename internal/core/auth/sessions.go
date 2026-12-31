package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/secret"
	"example.com/myapp/internal/core/users"
)

// A session also ends when nobody uses it for this long.
const unusedLifetime = 7 * 24 * time.Hour

// CreateSession returns the secret for the cookie. The database keeps only its hash.
func CreateSession(ctx context.Context, tx db.Tx, userID uuid.UUID, lifetime time.Duration) (string, error) {
	token, hash := secret.New()
	now := db.Now()
	err := queries.New(tx).CreateSession(ctx, queries.CreateSessionParams{TokenHash: hash, UserID: userID, Now: now, ExpiresAt: now.Add(lifetime)})
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	return token, nil
}

// sessionUser returns the user of a session that still works, or ErrNotFound. It reads the
// rights of the user each time, so a change works at once.
func sessionUser(ctx context.Context, tx db.Tx, token string) (users.Actor, error) {
	q, hash, now := queries.New(tx), secret.Hash(token), db.Now()
	session, err := q.GetSession(ctx, queries.GetSessionParams{TokenHash: hash, Now: now, UsedAfter: now.Add(-unusedLifetime)})
	if err := db.Found(err, "get session"); err != nil {
		return users.Actor{}, err
	}
	// Not at every request, because writing is slower than reading.
	if now.Sub(session.SeenAt) > time.Hour {
		if err := q.SeeSession(ctx, queries.SeeSessionParams{TokenHash: hash, Now: now}); err != nil {
			return users.Actor{}, fmt.Errorf("update session: %w", err)
		}
	}
	return users.FindActor(ctx, tx, session.UserID)
}

func deleteSession(ctx context.Context, tx db.Tx, token string) error {
	return queries.New(tx).DeleteSession(ctx, secret.Hash(token))
}

// DeleteUserSessions signs a user out everywhere.
func DeleteUserSessions(ctx context.Context, tx db.Tx, userID uuid.UUID) (int64, error) {
	return queries.New(tx).DeleteUserSessions(ctx, userID)
}

func deleteExpiredSessions(ctx context.Context, tx db.Tx) (int64, error) {
	now := db.Now()
	return queries.New(tx).DeleteExpiredSessions(ctx, queries.DeleteExpiredSessionsParams{Now: now, UsedAfter: now.Add(-unusedLifetime)})
}
