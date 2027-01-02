// Package testdb gives each test its own empty, migrated database. The tests use it with the
// same limited role as the running app, so Postgres keeps the teams apart in the tests too.
package testdb

import (
	"context"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/users"
)

const appRole = "app_test"

// template is migrated once per test binary. Copying it is much faster than migrating again.
var template = sync.OnceValues(func() (string, error) {
	// Test binaries run at the same time, and roles belong to the whole server.
	createRole := `DO $$ BEGIN CREATE ROLE ` + appRole + ` LOGIN PASSWORD 'test';
		EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL; END $$`
	if err := execute("", createRole); err != nil {
		return "", err
	}
	name := newName()
	if err := execute("", "CREATE DATABASE "+name); err != nil {
		return "", err
	}
	return name, migrate(name)
})

// New returns an empty database. It needs TEST_DATABASE_URL, which `make check` sets. It never
// skips a test: a skipped test proves nothing.
func New(t *testing.T) *db.Database { return NewWith(t, "") }

// NewWith also runs statements as the owner of the tables, as a migration would.
func NewWith(t *testing.T, statements string) *db.Database {
	t.Helper()
	slog.SetLogLoggerLevel(slog.LevelWarn) // a failed test shows only what went wrong
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Fatal("needs a database: run `make check`, or set TEST_DATABASE_URL")
	}
	source, err := template()
	if err != nil {
		t.Fatalf("prepare database: %v", err)
	}
	name := newName()
	if err := execute("", "CREATE DATABASE "+name+" TEMPLATE "+source); err != nil {
		t.Fatalf("create database: %v", err)
	}
	if statements != "" {
		if err := execute(name, statements); err != nil {
			t.Fatalf("change database: %v", err)
		}
		if err := migrate(name); err != nil { // gives the role of the app access to new tables
			t.Fatalf("migrate: %v", err)
		}
	}
	database, err := db.Open(t.Context(), addressOf(name, url.UserPassword(appRole, "test")))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() {
		database.Close()
		if err := execute("", "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Errorf("drop database: %v", err)
		}
	})
	return database
}

// Issuer is the sign-in service of the people that NewUser makes.
const Issuer = "test"

// NewUser saves a user with a team of their own, as a sign-in would.
func NewUser(t *testing.T, database *db.Database, name string, isAdmin bool) users.Person {
	t.Helper()
	user, err := db.InCore(t.Context(), database, func(tx db.Tx) (users.Person, error) {
		id, err := users.SaveSignIn(t.Context(), tx, users.Identity{
			Issuer: Issuer, Subject: name, Email: name + "@example.com", EmailVerified: new(true), Name: name, IsAdmin: isAdmin,
		}, teams.Welcome{})
		if err != nil {
			return users.Person{}, err
		}
		return users.Get(t.Context(), tx, id)
	})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	return user
}

func migrate(name string) error {
	return db.Migrate(context.Background(), db.MigrateConfig{
		OwnerURL: addressOf(name, nil), AppURL: addressOf(name, url.User(appRole)),
	})
}

func newName() string { return "test_" + strings.ReplaceAll(uuid.NewString(), "-", "") }

// addressOf returns the address of a database, for the owner of the tables or for another user.
func addressOf(name string, user *url.Userinfo) string {
	address, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		panic("TEST_DATABASE_URL is not a valid address")
	}
	if name != "" {
		address.Path = "/" + name
	}
	if user != nil {
		address.User = user
	}
	return address.String()
}

func execute(name, statements string) error {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, addressOf(name, nil))
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, statements)
	return err
}
