// Package testdb gives each test its own empty, migrated database. The tests use it with the
// same limited role as the running app, so Postgres keeps the teams apart in the tests too.
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/jackc/pgx/v5"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/users"
)

const appRole = "app_test"

var (
	program = newProgram() // every database of this test program starts with this
	made    atomic.Int32   // the number of databases
	running *pgx.Conn      // while it is open, others leave those databases alone
)

// Main runs the tests of a package, and then removes their databases. Each package that uses a
// database needs it, because Go tells nothing else when the last test is done:
//
//	func TestMain(m *testing.M) { testdb.Main(m) }
func Main(m *testing.M) {
	if os.Getenv("TEST_DATABASE_URL") == "" {
		m.Run() // each test that needs a database says what to do
		return
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, addressOf("", nil))
	if err == nil {
		_, err = conn.Exec(ctx, "SELECT set_config('application_name', $1, false)", program)
	}
	if err == nil {
		err = dropLeftovers(ctx, conn)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "connect to the test database:", err)
		os.Exit(1)
	}
	running = conn
	end := sync.OnceFunc(func() {
		if err := drop(ctx, conn, "SELECT datname FROM pg_database WHERE starts_with(datname, $1)", program+"_"); err != nil {
			fmt.Fprintln(os.Stderr, "remove the test databases:", err)
		}
		conn.Close(ctx)
	})
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		end()
		os.Exit(1)
	}()
	m.Run()
	end()
}

// dropLeftovers is for programs that were killed, so they could not clean up. They are not connected any more.
func dropLeftovers(ctx context.Context, conn *pgx.Conn) error {
	return drop(ctx, conn, `SELECT datname FROM pg_database WHERE datname ~ '^apptest_[0-9a-f]{16}_[0-9]+$'
		AND NOT EXISTS (SELECT FROM pg_stat_activity WHERE application_name = left(pg_database.datname, 24))`)
}

// drop removes the databases that a query finds. Another program can be removing the same ones.
func drop(ctx context.Context, conn *pgx.Conn, query string, values ...any) error {
	rows, err := conn.Query(ctx, query, values...)
	if err != nil {
		return err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, name := range names {
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)"); err != nil {
			slog.Warn("test database not removed", "cause", err)
		}
	}
	return nil
}

func newProgram() string {
	id := make([]byte, 8)
	rand.Read(id)
	return "apptest_" + hex.EncodeToString(id)
}

// template is migrated once per test program. Copying it is much faster than migrating again.
var template = sync.OnceValues(func() (string, error) {
	// Test programs run at the same time, and roles belong to the whole server.
	createRole := `DO $$ BEGIN CREATE ROLE ` + appRole + ` LOGIN PASSWORD 'test';
		EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL; END $$`
	if err := execute("", createRole); err != nil {
		return "", err
	}
	name := newName()
	if err := execute("", "CREATE DATABASE "+name); err != nil {
		return "", err
	}
	return name, db.Migrate(context.Background(), settingsOf(name), false)
})

// New returns an empty database. It needs TEST_DATABASE_URL, which `make check` sets. It never
// skips a test: a skipped test proves nothing.
func New(t *testing.T) *db.Database { return NewWith(t, "") }

// NewWith also runs statements as the owner of the tables, as a migration would.
func NewWith(t *testing.T, statements string) *db.Database {
	t.Helper()
	settings := Change(t, statements)
	if statements != "" {
		if err := db.Migrate(t.Context(), settings, false); err != nil { // gives the role of the app access to new tables
			t.Fatalf("migrate: %v", err)
		}
	}
	database, err := db.Open(t.Context(), settings.AppURL)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(database.Close)
	return database
}

// Change makes a database, runs statements as the owner of the tables, and returns how to migrate it.
func Change(t *testing.T, statements string) db.MigrateConfig {
	t.Helper()
	slog.SetLogLoggerLevel(slog.LevelWarn) // a failed test shows only what went wrong
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Fatal("needs a database: run `make check`, or set TEST_DATABASE_URL")
	}
	if running == nil {
		t.Fatal("add this to the tests of this package: func TestMain(m *testing.M) { testdb.Main(m) }")
	}
	source, err := template()
	if err != nil {
		t.Fatalf("prepare database: %v", err)
	}
	name := newName()
	if err := execute("", "CREATE DATABASE "+name+" TEMPLATE "+source); err != nil {
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() {
		if err := execute("", "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Errorf("drop database: %v", err)
		}
	})
	if statements != "" {
		if err := execute(name, statements); err != nil {
			t.Fatalf("change database: %v", err)
		}
	}
	return settingsOf(name)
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

func settingsOf(name string) db.MigrateConfig {
	return db.MigrateConfig{OwnerURL: addressOf(name, nil), AppURL: addressOf(name, url.UserPassword(appRole, "test"))}
}

func newName() string { return fmt.Sprintf("%s_%d", program, made.Add(1)) }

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
