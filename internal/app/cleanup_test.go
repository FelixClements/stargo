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
	used := uuid.New()
	_, err := db.InTx(t.Context(), app.Database.Team(app.Owner.Team, app.Owner.UserID), func(tx db.Tx) (any, error) {
		return tx.Exec(t.Context(), "INSERT INTO files (id, name, type, size, created_at) VALUES ($1, 'x.txt', 'text/plain', 1, now())", used)
	})
	if err != nil {
		t.Fatal(err)
	}
	stay := []string{save(used.String(), 99*time.Hour), save(uuid.NewString(), 47*time.Hour), save(uuid.NewString()+".part", time.Hour), save("of somebody else.txt", 99*time.Hour)}
	save(uuid.NewString(), 49*time.Hour)
	save(uuid.NewString()+".part", 49*time.Hour)

	app.StartJobs()
	slices.Sort(stay)
	var names []string
	for range 100 {
		entries, err := os.ReadDir(app.Files)
		if err != nil {
			t.Fatal(err)
		}
		names = names[:0]
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		if len(names) <= len(stay) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !slices.Equal(names, stay) {
		t.Errorf("got %v, want %v", names, stay)
	}
}
