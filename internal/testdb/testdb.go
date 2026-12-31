// Package testdb gives each test its own empty, migrated database.
package testdb

import (
	"context"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"example.com/myapp/internal/store"
)

// template is migrated once per test binary. Copying it is much faster than migrating again.
var template = sync.OnceValues(func() (string, error) {
	name := newName()
	if err := execute("CREATE DATABASE " + name); err != nil {
		return "", err
	}
	address := addressOf(name)
	return name, store.Migrate(context.Background(), store.Config{URL: address, MigrateURL: address})
})

// New needs TEST_DATABASE_URL, which `make check` sets. It never skips a test: a
// skipped test proves nothing.
func New(t *testing.T) *store.Store {
	t.Helper()
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Fatal("needs a database: run `make check`, or set TEST_DATABASE_URL")
	}
	source, err := template()
	if err != nil {
		t.Fatalf("prepare database: %v", err)
	}
	name := newName()
	if err := execute("CREATE DATABASE " + name + " TEMPLATE " + source); err != nil {
		t.Fatalf("create database: %v", err)
	}
	db, err := store.Open(t.Context(), addressOf(name))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() {
		db.Close()
		if err := execute("DROP DATABASE " + name + " WITH (FORCE)"); err != nil {
			t.Errorf("drop database: %v", err)
		}
	})
	return db
}

// NewUser saves a user, as a sign-in would.
func NewUser(t *testing.T, db *store.Store, name string, isAdmin bool) store.Actor {
	t.Helper()
	user, err := db.SaveSignIn(t.Context(), store.Identity{
		Issuer: "test", Subject: name, Email: name + "@example.com", Name: name, IsAdmin: isAdmin,
	})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	return user
}

func newName() string { return "test_" + strings.ReplaceAll(uuid.NewString(), "-", "") }

func addressOf(name string) string {
	address, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		panic("TEST_DATABASE_URL is not a valid address")
	}
	address.Path = "/" + name
	return address.String()
}

func execute(statement string) error {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, statement)
	return err
}
