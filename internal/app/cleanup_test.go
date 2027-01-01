package app_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/apptest"
	"example.com/myapp/internal/core/db"
)

// A file without a record stays for a while, because a request can still be busy with it, and because
// the next backup must have it. What is in use stays.
func TestCleanup(t *testing.T) {
	app := apptest.New(t)
	save := func(name string, age time.Duration) string {
		t.Helper()
		path := filepath.Join(app.Files, name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, time.Time{}, time.Now().Add(-age)); err != nil {
			t.Fatal(err)
		}
		return name
	}
	used, back := uuid.New(), uuid.New()
	_, err := db.InTx(t.Context(), app.Database.Team(app.Owner.Team, app.Owner.UserID), func(tx db.Tx) (any, error) {
		return tx.Exec(t.Context(), "INSERT INTO files (id, name, type, size, created_at) SELECT id, 'x.txt', 'text/plain', 1, now() FROM unnest($1::uuid[]) AS id", []uuid.UUID{used, back})
	})
	if err != nil {
		t.Fatal(err)
	}
	unused := uuid.NewString()
	save(back.String()+".gone", 99*time.Hour)
	save(unused, 99*time.Hour)
	save(uuid.NewString()+".gone", 49*time.Hour)
	save(uuid.NewString()+".part", 49*time.Hour)
	stay := []string{
		save(used.String(), 99*time.Hour), back.String(), save(uuid.NewString(), time.Minute), unused + ".gone", save(uuid.NewString()+".gone", 47*time.Hour),
		save(uuid.NewString()+".part", 47*time.Hour), save("of somebody else.txt", 99*time.Hour),
	}

	app.StartJobs()
	slices.Sort(stay)
	var names []string
	for range 100 {
		names = onDisk(t, app)
		if slices.Equal(names, stay) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !slices.Equal(names, stay) {
		t.Errorf("got %v, want %v", names, stay)
	}
}
