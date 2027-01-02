package auth

import (
	"context"
	"testing"
	"time"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/jobs"
	"example.com/myapp/internal/core/testdb"
)

// The cleanup removes many records at once. If it waited for one that somebody uses, that person
// could be waiting for another one that the cleanup already has.
func TestCleanupWaitsForNobody(t *testing.T) {
	database := testdb.New(t)
	testdb.NewUser(t, database, "somebody", false)
	do := func(tx db.Tx, statement string) int64 {
		t.Helper()
		tag, err := tx.Exec(t.Context(), statement)
		if err != nil {
			t.Fatal(err)
		}
		return tag.RowsAffected()
	}
	inCore := func(fn func(tx db.Tx)) {
		t.Helper()
		if _, err := db.InCore(t.Context(), database, func(tx db.Tx) (any, error) { fn(tx); return nil, nil }); err != nil {
			t.Fatal(err)
		}
	}
	old := map[string]string{
		"email_links":    "INSERT INTO email_links (id, email, purpose, token_hash, expires_at) SELECT gen_random_uuid(), 'a@example.com', 'reset', uuid_send(gen_random_uuid()), now() FROM generate_series(1, 2)",
		"invitations":    "INSERT INTO invitations SELECT gen_random_uuid(), team_id, n || '@example.com', 'member', user_id, NULL, now(), now() FROM team_members, generate_series(1, 2) AS n",
		"attempts":       "INSERT INTO attempts SELECT uuid_send(gen_random_uuid()), 1, now() FROM generate_series(1, 2)",
		"sessions":       "INSERT INTO sessions SELECT uuid_send(gen_random_uuid()), id, now(), now(), now() FROM users, generate_series(1, 2)",
		"sign_in_starts": "INSERT INTO sign_in_starts SELECT uuid_send(gen_random_uuid()), 'sign-in', NULL, 'n', 'v', '/', now() FROM generate_series(1, 2)",
		"notices":        "INSERT INTO notices SELECT gen_random_uuid(), 'a@example.com', 'deleted', gen_random_uuid(), now() - interval '31 days' FROM generate_series(1, 2)",
	}
	inCore(func(tx db.Tx) {
		for _, insert := range old {
			do(tx, insert)
		}
	})
	clean := func() error {
		ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
		defer stop()
		return cleanUp(ctx, jobs.Deps{Database: database}, cleanup{})
	}
	inCore(func(tx db.Tx) {
		for table := range old {
			do(tx, "SELECT FROM "+table+" LIMIT 1 FOR UPDATE")
		}
		if err := clean(); err != nil {
			t.Fatalf("the cleanup waited: %v", err)
		}
		for table := range old {
			if left := do(tx, "SELECT FROM "+table); left != 1 {
				t.Errorf("%s: %d records are left, want only the one in use", table, left)
			}
		}
	})
	if err := clean(); err != nil {
		t.Fatal(err)
	}
	inCore(func(tx db.Tx) {
		for table := range old {
			if left := do(tx, "SELECT FROM "+table); left != 0 {
				t.Errorf("%s: %d records are left, want none", table, left)
			}
		}
	})
}
