package app_test

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/apptest"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/files"
	"example.com/myapp/internal/core/problem"
	"example.com/myapp/internal/core/teams"
)

func openFiles(t *testing.T, app apptest.App) *files.Store {
	t.Helper()
	store, err := files.Open(files.Config{Folder: app.Files, PerTeam: 30 << 20}, app.Database)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// onDisk returns the names in the folder.
func onDisk(t *testing.T, app apptest.App) []string {
	t.Helper()
	entries, err := os.ReadDir(app.Files)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func memberOf(app apptest.App, person apptest.Person) teams.Member {
	return teams.Member{Team: app.Database.Team(person.Team, person.UserID), UserID: person.UserID, Role: teams.RoleMember}
}

type reading func()

func (r reading) Read(p []byte) (int, error) { r(); return copy(p, "%PDF-1.7\n"), io.EOF }

// Somebody who may not change a record cannot fill the disk, and who loses that right halfway is too late.
func TestRightsBeforeAndAfterTheContent(t *testing.T) {
	app := apptest.New(t)
	store := openFiles(t, app)
	for name, test := range map[string]struct{ before, after error }{
		"never had the right": {before: teams.ErrNotAllowed},
		"lost it halfway":     {after: teams.ErrNotAllowed},
	} {
		read := false
		mayChange := func(db.Tx) error {
			if read {
				return test.after
			}
			return test.before
		}
		linked := func(db.Tx, files.File) error { t.Errorf("%s: the file is added", name); return nil }
		_, err := store.Add(t.Context(), memberOf(app, app.Member), "x.pdf", reading(func() { read = true }), mayChange, linked)
		if !errors.Is(err, teams.ErrNotAllowed) || read != (test.before == nil) {
			t.Errorf("%s: got error %v, and the content is read: %v", name, err, read)
		}
	}
	if left := onDisk(t, app); len(left) != 0 {
		t.Errorf("these files stay: %v", left)
	}
}

// Deleted files still take space for two days, so adding and deleting again and again has an end.
func TestMegabytesPerDay(t *testing.T) {
	app := apptest.New(t)
	store := openFiles(t, app)
	add := func(person apptest.Person) int {
		t.Helper()
		content := strings.NewReader("%PDF-1.7\n" + strings.Repeat("x", 2<<20)) // counts as 3 MB
		_, err := store.Add(t.Context(), memberOf(app, person), "x.pdf", content, func(db.Tx) error { return nil }, func(db.Tx, files.File) error { return nil })
		var refused problem.Error
		if err != nil && !errors.As(err, &refused) {
			t.Fatal(err)
		}
		return refused.Status
	}
	earlier := func(from, to int) {
		t.Helper()
		err := db.DoInCore(t.Context(), app.Database, func(tx db.Tx) error {
			_, err := tx.Exec(t.Context(), "UPDATE attempts SET count = $2 WHERE count = $1", from, to)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	got := []int{add(app.Member)}
	earlier(3, 997)
	got = append(got, add(app.Member), add(app.Member), add(app.Manager)) // the third is too much for one person
	earlier(1003, 2998)
	got = append(got, add(app.Owner)) // and this for the team
	if want := []int{0, 0, http.StatusTooManyRequests, 0, http.StatusTooManyRequests}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if left := onDisk(t, app); len(left) != 3 {
		t.Errorf("got %d files, want 3", len(left))
	}
}

// A backup from before somebody deleted an old file needs it, and so does the database from before a
// restore. So the days count from when the file was no longer used, not from when it was added.
func TestContentStaysForTwoDays(t *testing.T) {
	app := apptest.New(t)
	store := openFiles(t, app)
	id := uuid.New()
	path := filepath.Join(app.Files, id.String())
	inDatabase := func(sql string) {
		t.Helper()
		_, err := db.InTx(t.Context(), app.Database.Team(app.Owner.Team, app.Owner.UserID), func(tx db.Tx) (any, error) { return tx.Exec(t.Context(), sql, id) })
		if err != nil {
			t.Fatal(err)
		}
	}
	later := func(name string, age time.Duration) {
		t.Helper()
		if err := os.Chtimes(name, time.Time{}, time.Now().Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	cleanTwice := func(when string, want ...string) {
		t.Helper()
		if err := errors.Join(store.Clean(t.Context()), store.Clean(t.Context())); err != nil {
			t.Fatal(err)
		}
		if got := onDisk(t, app); !slices.Equal(got, want) {
			t.Fatalf("%s: got %v, want %v", when, got, want)
		}
	}
	const add = "INSERT INTO files (id, name, type, size, created_at) VALUES ($1, 'x.txt', 'text/plain', 1, now())"
	inDatabase(add)
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	later(path, 90*24*time.Hour)
	cleanTwice("in use", id.String())
	inDatabase("DELETE FROM files WHERE id = $1")
	cleanTwice("just deleted", id.String()+".gone")
	later(path+".gone", 47*time.Hour)
	inDatabase(add)
	cleanTwice("back in the database", id.String())
	inDatabase("DELETE FROM files WHERE id = $1")
	cleanTwice("deleted again", id.String()+".gone")
	later(path+".gone", 49*time.Hour)
	cleanTwice("two days later")
}
