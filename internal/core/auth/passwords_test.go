package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/problem"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/testdb"
	"example.com/myapp/internal/core/users"
	"example.com/myapp/internal/gen/api"
)

func TestPasswords(t *testing.T) {
	ctx := t.Context()
	first, err := hashPassword(ctx, "a long password")
	if err != nil {
		t.Fatal(err)
	}
	second, err := hashPassword(ctx, "a long password")
	if err != nil || first == second || !strings.HasPrefix(first, "$argon2id$v=19$m=47104,t=2,p=1$") {
		t.Errorf("got %s and %s and error %v, want two different hashes", first, second, err)
	}
	// Made by another program, argon2-cffi, with a lower cost.
	const older = "$argon2id$v=19$m=4096,t=1,p=1$c2FsdHNhbHQxMjM0NTY3OA$HuF5JMz13McvysKUO8mXVxDfF7xO8Rf9wfyW/ZYRl6I"
	for _, test := range []struct {
		password, hash string
		want           bool
	}{
		{"a long password", first, true}, {"a long password", second, true}, {"a long password", older, true},
		{"A long password", first, false}, {"", first, false}, {"another", older, false}, {"", noAccount, false}, {"a long password", noAccount, false},
	} {
		if got, err := passwordFits(ctx, test.password, test.hash); err != nil || got != test.want {
			t.Errorf("%q with %s: got %v and error %v, want %v", test.password, test.hash, got, err, test.want)
		}
	}
	for _, broken := range []string{"", "x", "$argon2i$v=19$m=8,t=1,p=1$AAAA$AAAA", first[:len(first)-4], strings.Replace(first, "v=19", "v=16", 1)} {
		if fits, err := passwordFits(ctx, "a long password", broken); err == nil || fits {
			t.Errorf("%q is accepted as a hash", broken)
		}
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	for range cap(hashing) {
		hashing <- struct{}{}
	}
	if _, err := hashPassword(gone, "a long password"); err == nil {
		t.Error("more passwords at the same time than there is memory for")
	}
	for range cap(hashing) {
		<-hashing
	}
}

// Everybody who signs in waits for the slow work of others. So nobody gets to do it without end.
func TestNewPasswordCountsBeforeTheSlowWork(t *testing.T) {
	database := testdb.New(t)
	a := New(config.Config{}, Config{}, teams.Welcome{}, database, nil)
	try := func(userID uuid.UUID) error {
		session, err := db.InCore(t.Context(), database, func(tx db.Tx) (string, error) {
			return CreateSession(t.Context(), tx, userID, time.Hour, db.Now(), "")
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx, stop := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer stop()
		ctx = context.WithValue(users.WithActor(ctx, users.Actor{UserID: userID}), visitorKey{}, visitor{session: session})
		_, err = a.AccountApiChangePassword(ctx, api.AccountApiChangePasswordRequestObject{Body: &api.PasswordChange{Password: "a long password"}})
		return err
	}
	nora, err := db.InCore(t.Context(), database, func(tx db.Tx) (uuid.UUID, error) {
		return createAccount(t.Context(), tx, "nora@example.com", "Nora", "old")
	})
	if err != nil {
		t.Fatal(err)
	}
	for range cap(hashing) {
		hashing <- struct{}{}
		defer func() { <-hashing }()
	}
	if err := try(testdb.NewUser(t, database, "somebody", false).UserID); !errors.Is(err, errNoPassword) {
		t.Errorf("with single sign-on: got %v, want that there is no password", err)
	}
	for i := range 6 {
		var refused problem.Error
		err := try(nora)
		if tooMany := errors.As(err, &refused) && refused.Status == http.StatusTooManyRequests; tooMany != (i == 5) || !tooMany && !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("time %d: got %v", i+1, err)
		}
	}
}

// Somebody signs in with the old password, and is between checking it and starting the session
// when the owner of the account chooses a new one. That session must end too.
func TestNewPasswordWaitsForASignIn(t *testing.T) {
	database := testdb.New(t)
	ctx := t.Context()
	inCore := func(fn func(tx db.Tx) (int64, error)) int64 {
		result, err := db.InCore(ctx, database, fn)
		if err != nil {
			t.Error(err)
		}
		return result
	}
	var user uuid.UUID
	inCore(func(tx db.Tx) (int64, error) {
		var err error
		user, err = createAccount(ctx, tx, "nora@example.com", "Nora", "old")
		return 0, err
	})
	var reset sync.WaitGroup
	inCore(func(tx db.Tx) (int64, error) {
		if _, err := queries.New(tx).KeepPassword(ctx, queries.KeepPasswordParams{UserID: user, Hash: "old"}); err != nil {
			return 0, err
		}
		reset.Go(func() {
			inCore(func(tx db.Tx) (int64, error) {
				if _, err := queries.New(tx).ChangePassword(ctx, queries.ChangePasswordParams{Email: "nora@example.com", Hash: "new", Now: db.Now()}); err != nil {
					return 0, err
				}
				return DeleteUserSessions(ctx, tx, user)
			})
		})
		time.Sleep(300 * time.Millisecond)
		_, err := CreateSession(ctx, tx, user, time.Hour, db.Now(), "")
		return 0, err
	})
	reset.Wait()
	if left := inCore(func(tx db.Tx) (int64, error) { return DeleteUserSessions(ctx, tx, user) }); left != 0 {
		t.Error("a session with the old password is left")
	}
}
