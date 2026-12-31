// Package db opens the database, runs the migrations and starts every transaction.
//
// All queries are in .sql files next to the code that uses them, and run in a transaction:
//
//	item, err := db.InTx(ctx, database, func(tx db.Tx) (Item, error) { return get(ctx, tx, id) })
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/riverqueue/river/riverdriver"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	files "example.com/myapp/db"
	"example.com/myapp/internal/core/config"
)

// Database is the whole database. Queries go through InTx.
type Database struct{ pool *pgxpool.Pool }

// Tx is a transaction. Only the generated code of sqlc and the job queue use its methods.
type Tx struct{ raw pgx.Tx }

func (tx Tx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return tx.raw.Exec(ctx, sql, args...)
}

func (tx Tx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return tx.raw.Query(ctx, sql, args...)
}

func (tx Tx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return tx.raw.QueryRow(ctx, sql, args...)
}

// ForJobs is for the job queue, which adds jobs in the same transaction.
func (tx Tx) ForJobs() pgx.Tx { return tx.raw }

// InTx runs fn in one transaction. When fn returns an error, nothing is saved, including
// jobs added in it.
func InTx[T any](ctx context.Context, database *Database, fn func(tx Tx) (T, error)) (T, error) {
	var result T
	err := pgx.BeginFunc(ctx, database.pool, func(raw pgx.Tx) error {
		var err error
		result, err = fn(Tx{raw})
		return err
	})
	return result, err
}

type Config struct {
	// URL is what the running app uses.
	URL string
	// MigrateURL belongs to the role that owns the tables. By default the same as URL.
	MigrateURL string
}

func LoadConfig(env *config.Env) Config {
	url := env.Required("DATABASE_URL")
	return Config{URL: url, MigrateURL: env.Optional("MIGRATE_DATABASE_URL", url)}
}

// Open connects to the database.
func Open(ctx context.Context, url string) (*Database, error) {
	settings, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, errors.New("DATABASE_URL is not a valid Postgres address")
	}
	settings.MaxConnLifetime = 30 * time.Minute
	pool, err := pgxpool.NewWithConfig(ctx, settings)
	if err != nil {
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	return &Database{pool}, nil
}

func (d *Database) Close() { d.pool.Close() }

func (d *Database) Ping(ctx context.Context) error { return d.pool.Ping(ctx) }

// JobDriver connects the job queue to the same database.
func (d *Database) JobDriver() riverdriver.Driver[pgx.Tx] { return riverpgxv5.New(d.pool) }

func migrations(sqlDB *sql.DB) (*goose.Provider, error) {
	files, err := fs.Sub(files.Migrations, "migrations")
	if err != nil {
		return nil, err
	}
	return goose.NewProvider(goose.DialectPostgres, sqlDB, files)
}

// Migrate brings the tables of the app and of the job queue up to date. Then it
// gives the role in Config.URL access to the data, but not to the schema.
func Migrate(ctx context.Context, config Config) error {
	owner, err := Open(ctx, config.MigrateURL)
	if err != nil {
		return err
	}
	defer owner.Close()
	sqlDB := stdlib.OpenDBFromPool(owner.pool)
	defer sqlDB.Close()

	provider, err := migrations(sqlDB)
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	results, err := provider.Up(ctx)
	if err != nil {
		return fmt.Errorf("migrate app tables: %w", err)
	}
	for _, result := range results {
		slog.InfoContext(ctx, "migrated", "file", result.Source.Path)
	}

	jobTables, err := rivermigrate.New(riverpgxv5.New(owner.pool), nil)
	if err != nil {
		return err
	}
	if _, err := jobTables.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return fmt.Errorf("migrate job tables: %w", err)
	}
	return grantToAppRole(ctx, owner.pool, config)
}

func grantToAppRole(ctx context.Context, pool *pgxpool.Pool, config Config) error {
	appConfig, err := pgx.ParseConfig(config.URL)
	if err != nil {
		return errors.New("DATABASE_URL is not a valid Postgres address")
	}
	if appConfig.User == pool.Config().ConnConfig.User {
		slog.WarnContext(ctx, "the app uses the owner role of the database; a separate role in MIGRATE_DATABASE_URL is safer")
		return nil
	}
	role := pgx.Identifier{appConfig.User}.Sanitize()
	for _, statement := range []string{
		"GRANT USAGE ON SCHEMA public TO " + role,
		"GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO " + role,
		"GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO " + role,
		"REVOKE INSERT, UPDATE, DELETE ON goose_db_version, river_migration FROM " + role,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			return fmt.Errorf("grant access to the app role: %w", err)
		}
	}
	return nil
}

// CheckSchema returns an error when migrations still have to run.
func (d *Database) CheckSchema(ctx context.Context) error {
	sqlDB := stdlib.OpenDBFromPool(d.pool)
	defer sqlDB.Close()
	provider, err := migrations(sqlDB)
	if err != nil {
		return err
	}
	pending, err := provider.HasPending(ctx)
	if err != nil {
		return fmt.Errorf("check migrations (did `migrate` run?): %w", err)
	}
	jobTables, err := rivermigrate.New(riverpgxv5.New(d.pool), nil)
	if err != nil {
		return err
	}
	jobs, err := jobTables.Validate(ctx, nil)
	if err != nil {
		return fmt.Errorf("check job tables: %w", err)
	}
	if pending || !jobs.OK {
		return errors.New("the database is behind this version of the app: run `migrate` first")
	}
	return nil
}
