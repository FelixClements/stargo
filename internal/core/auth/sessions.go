package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/problem"
	"example.com/myapp/internal/core/secret"
	"example.com/myapp/internal/core/users"
)

// A session also ends when nobody uses it for this long.
const unusedLifetime = 7 * 24 * time.Hour

// For this long after somebody showed who they are, they can do what needs a recent sign-in.
const provenLifetime = 10 * time.Minute

var (
	errSessionGone = problem.New(http.StatusUnauthorized, "not_signed_in", "Sign in first")
	errProveFirst  = problem.New(http.StatusForbidden, "prove_first", "This needs a recent sign-in. First show that it is you.")
)

// CreateSession returns the secret for the cookie. The database keeps only its hash. It refuses
// somebody who is blocked. A person can have shown who they are before the session starts.
func CreateSession(ctx context.Context, tx db.Tx, userID uuid.UUID, lifetime time.Duration, provenAt time.Time, device string) (string, error) {
	if err := users.Hold(ctx, tx, userID); err != nil {
		return "", err
	}
	token, hash := secret.New()
	now := db.Now()
	err := queries.New(tx).CreateSession(ctx, queries.CreateSessionParams{
		TokenHash: hash, UserID: userID, Now: now, ExpiresAt: now.Add(lifetime), ProvenAt: provenAt, Device: device,
	})
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	return token, nil
}

// findSession returns a session that still works, or ErrNotFound.
func findSession(ctx context.Context, tx db.Tx, token string) (queries.Session, error) {
	now := db.Now()
	session, err := queries.New(tx).GetSession(ctx, queries.GetSessionParams{TokenHash: secret.Hash(token), Now: now, UsedAfter: now.Add(-unusedLifetime)})
	return session, db.Found(err, "get session")
}

// sessionUser returns the user of a session that still works, or ErrNotFound. It reads the
// rights of the user each time, so a change works at once.
func (a *Auth) sessionUser(ctx context.Context, tx db.Tx, token string) (users.Actor, error) {
	session, err := findSession(ctx, tx, token)
	if err != nil {
		return users.Actor{}, err
	}
	// Not at every request, because writing is slower than reading.
	if now := db.Now(); now.Sub(session.SeenAt) > time.Hour {
		if err := queries.New(tx).SeeSession(ctx, queries.SeeSessionParams{TokenHash: session.TokenHash, Now: now}); err != nil {
			return users.Actor{}, fmt.Errorf("update session: %w", err)
		}
	}
	return users.FindActor(ctx, tx, session.UserID, a.ways())
}

func isProven(session queries.Session) bool {
	return db.Now().Before(session.ProvenAt.Add(provenLifetime))
}

func deleteSession(ctx context.Context, tx db.Tx, token string) error {
	return queries.New(tx).DeleteSession(ctx, secret.Hash(token))
}

// DeleteUserSessions signs a user out everywhere, also in a sign-in that is almost done.
func DeleteUserSessions(ctx context.Context, tx db.Tx, userID uuid.UUID) (int64, error) {
	if err := users.HoldForChange(ctx, tx, userID); err != nil && !errors.Is(err, users.ErrBlocked) {
		return 0, err
	}
	return queries.New(tx).DeleteUserSessions(ctx, queries.DeleteUserSessionsParams{UserID: userID, Except: nil})
}

func deleteExpiredSessions(ctx context.Context, tx db.Tx) (int64, error) {
	now := db.Now()
	return queries.New(tx).DeleteExpiredSessions(ctx, queries.DeleteExpiredSessionsParams{Now: now, UsedAfter: now.Add(-unusedLifetime)})
}

// deviceOf makes a short name from what a browser tells about itself, such as "Firefox on Windows".
// The order matters: most browsers also mention the ones that they look like.
func deviceOf(userAgent string) string {
	first := func(names ...[2]string) string {
		for _, name := range names {
			if strings.Contains(userAgent, name[0]) {
				return name[1]
			}
		}
		return ""
	}
	browser := first([2]string{"Edg", "Edge"}, [2]string{"OPR/", "Opera"}, [2]string{"Firefox/", "Firefox"}, [2]string{"FxiOS/", "Firefox"},
		[2]string{"Chrome/", "Chrome"}, [2]string{"CriOS/", "Chrome"}, [2]string{"Safari/", "Safari"})
	system := first([2]string{"iPhone", "iPhone"}, [2]string{"iPad", "iPad"}, [2]string{"Android", "Android"}, [2]string{"Windows", "Windows"},
		[2]string{"Mac OS", "Mac"}, [2]string{"CrOS", "Chromebook"}, [2]string{"Linux", "Linux"})
	if browser == "" || system == "" {
		return browser + system
	}
	return browser + " on " + system
}
