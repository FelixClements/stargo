package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/riverqueue/river/riverdriver"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	"example.com/myapp/db"
	"example.com/myapp/internal/platform"
	"example.com/myapp/internal/store/gen"
)

// Tx is the transaction type of the chosen database.
type Tx = pgx.Tx

type connection struct {
	pool *pgxpool.Pool
	tx   pgx.Tx
}

type Config struct {
	// URL is what the running app uses.
	URL string
	// MigrateURL belongs to the role that owns the tables. By default the same as URL.
	MigrateURL string
}

func LoadConfig(env *platform.Env) Config {
	url := env.Required("DATABASE_URL")
	return Config{URL: url, MigrateURL: env.Optional("MIGRATE_DATABASE_URL", url)}
}

// Open connects to the database.
func Open(ctx context.Context, url string) (*Store, error) {
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, errors.New("DATABASE_URL is not a valid Postgres address")
	}
	config.MaxConnLifetime = 30 * time.Minute
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	return &Store{conn: connection{pool: pool}, q: gen.New(pool)}, nil
}

func (s *Store) Close() { s.conn.pool.Close() }

func (s *Store) Ping(ctx context.Context) error { return s.conn.pool.Ping(ctx) }

// JobDriver connects the job queue to the same database.
func (s *Store) JobDriver() riverdriver.Driver[Tx] { return riverpgxv5.New(s.conn.pool) }

// Tx returns the current transaction. It is only valid inside InTx.
func (s *Store) Tx() Tx { return s.conn.tx }

// InTx runs fn in one transaction. Use the store that fn receives. When fn
// returns an error, nothing is saved, including jobs added in it.
func (s *Store) InTx(ctx context.Context, fn func(tx *Store) error) error {
	return pgx.BeginFunc(ctx, s.conn.pool, func(tx pgx.Tx) error {
		return fn(&Store{conn: connection{pool: s.conn.pool, tx: tx}, q: s.q.WithTx(tx)})
	})
}

func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

func migrations(sqlDB *sql.DB) (*goose.Provider, error) {
	files, err := fs.Sub(db.Migrations, "migrations")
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
	sqlDB := stdlib.OpenDBFromPool(owner.conn.pool)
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

	jobTables, err := rivermigrate.New(riverpgxv5.New(owner.conn.pool), nil)
	if err != nil {
		return err
	}
	if _, err := jobTables.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return fmt.Errorf("migrate job tables: %w", err)
	}
	return grantToAppRole(ctx, owner.conn.pool, config)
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
func (s *Store) CheckSchema(ctx context.Context) error {
	sqlDB := stdlib.OpenDBFromPool(s.conn.pool)
	defer sqlDB.Close()
	provider, err := migrations(sqlDB)
	if err != nil {
		return err
	}
	pending, err := provider.HasPending(ctx)
	if err != nil {
		return fmt.Errorf("check migrations (did `migrate` run?): %w", err)
	}
	jobTables, err := rivermigrate.New(riverpgxv5.New(s.conn.pool), nil)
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
