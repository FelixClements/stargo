// Package db opens the database, runs the migrations and starts every transaction.
//
// Each transaction belongs to one team, and Postgres itself refuses the records of all
// others. All queries are in .sql files next to the code that uses them:
//
//	item, err := db.InTx(ctx, member.Team, func(tx db.Tx) (item, error) { return get(ctx, tx, id) })
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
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

// Database is the whole database. Only core has it. A feature gets a Team.
type Database struct{ pool *pgxpool.Pool }

// Team is the part of the database that belongs to one team, for one user. Handlers get it
// from teams.Current, and jobs from the job.
type Team struct {
	database *Database
	id, user uuid.UUID
	busy     *atomic.Bool
}

// Team does not check that the user is a member. Only the access check of the API and the
// job queue call it.
func (d *Database) Team(team, user uuid.UUID) Team {
	return Team{database: d, id: team, user: user, busy: &atomic.Bool{}}
}

// ID returns the team itself.
func (t Team) ID() uuid.UUID { return t.id }

// Tx is a transaction. Only the generated code of sqlc and the job queue use its methods.
type Tx struct {
	raw        pgx.Tx
	team, user uuid.UUID // zero in a transaction of core
}

func (tx Tx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return tx.raw.Exec(ctx, sql, args...)
}

func (tx Tx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return tx.raw.Query(ctx, sql, args...)
}

func (tx Tx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return tx.raw.QueryRow(ctx, sql, args...)
}

// ForJobs is for the job queue, which adds jobs in the same transaction, for the same team and user.
func (tx Tx) ForJobs() (raw pgx.Tx, team, user uuid.UUID) { return tx.raw, tx.team, tx.user }

// InTx runs fn in one transaction that reaches only the records of the team. When fn returns
// an error, nothing is saved, including jobs added in it.
func InTx[T any](ctx context.Context, team Team, fn func(tx Tx) (T, error)) (T, error) {
	var none T
	if team.database == nil || team.id == uuid.Nil {
		return none, errors.New("a transaction needs a team")
	}
	// A second transaction would save its changes also when the first one fails.
	if !team.busy.CompareAndSwap(false, true) {
		return none, errors.New("InTx inside InTx: use the tx of the first one for everything")
	}
	defer team.busy.Store(false)
	begin := "begin; set local app.team_id = '" + team.id.String() + "'"
	if team.user != uuid.Nil {
		begin += "; set local app.user_id = '" + team.user.String() + "'"
	}
	return run(ctx, team.database, begin, Tx{raw: nil, team: team.id, user: team.user}, fn)
}

// InCore is for core itself: it reaches users, sessions and teams, but no records of features.
func InCore[T any](ctx context.Context, database *Database, fn func(tx Tx) (T, error)) (T, error) {
	return run(ctx, database, "begin; set local app.core = 'on'", Tx{raw: nil, team: uuid.Nil, user: uuid.Nil}, fn)
}

// DoInCore is InCore without a result.
func DoInCore(ctx context.Context, database *Database, fn func(tx Tx) error) error {
	_, err := InCore(ctx, database, func(tx Tx) (struct{}, error) { return struct{}{}, fn(tx) })
	return err
}

func run[T any](ctx context.Context, database *Database, begin string, tx Tx, fn func(tx Tx) (T, error)) (T, error) {
	var result T
	err := pgx.BeginTxFunc(ctx, database.pool, pgx.TxOptions{BeginQuery: begin}, func(raw pgx.Tx) error {
		tx.raw = raw
		var err error
		result, err = fn(tx)
		return err
	})
	return result, err
}

// LoadConfig returns the address of the database for the running app.
func LoadConfig(env *config.Env) string { return env.Required("DATABASE_URL") }

// MigrateConfig has two roles: one owns the tables, and the other one is for the running app.
type MigrateConfig struct{ OwnerURL, AppURL string }

func LoadMigrateConfig(env *config.Env) MigrateConfig {
	return MigrateConfig{OwnerURL: env.Required("MIGRATE_DATABASE_URL"), AppURL: env.Required("DATABASE_URL")}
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
// gives the role of the running app access to the data, but not to the schema.
// After going back to an older version, there is nothing to migrate: see checkGoingBack.
func Migrate(ctx context.Context, config MigrateConfig, anyway bool) error {
	owner, err := Open(ctx, config.OwnerURL)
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
	if err := checkGoingBack(ctx, owner.pool, provider, anyway); err != nil {
		return fmt.Errorf("compare with the database: %w", err)
	}
	results, err := provider.Up(ctx)
	if partial, ok := errors.AsType[*goose.PartialError](err); ok && len(partial.Applied) > 0 {
		var stay []string
		for _, result := range partial.Applied {
			stay = append(stay, result.Source.Path)
		}
		err = fmt.Errorf("%w. These migrations worked, and stay: %s", err, strings.Join(stay, ", "))
	}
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
	return grantToAppRole(ctx, owner.pool, config.AppURL)
}

// Only tables that separate the teams, views that follow the same rules, and the job queue.
const grants = `DO $$
DECLARE
    role text := %s;
    target regclass;
BEGIN
    EXECUTE format('REVOKE ALL ON ALL TABLES IN SCHEMA public FROM %%I', role);
    EXECUTE format('GRANT USAGE ON SCHEMA public TO %%I', role);
    EXECUTE format('GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO %%I', role);
    FOR target IN SELECT oid FROM pg_class WHERE relnamespace = 'public'::regnamespace AND (relrowsecurity
        OR relname LIKE 'river\_%%' AND relkind = 'r' OR relkind = 'v' AND reloptions && '{security_invoker=true,security_invoker=on}') LOOP
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %%s TO %%I', target, role);
    END LOOP;
    EXECUTE format('REVOKE INSERT, UPDATE, DELETE ON river_migration, history FROM %%I', role);
    EXECUTE format('GRANT SELECT ON goose_db_version TO %%I', role);
END $$`

func grantToAppRole(ctx context.Context, pool *pgxpool.Pool, appURL string) error {
	app, err := pgx.ParseConfig(appURL)
	if err != nil {
		return errors.New("DATABASE_URL is not a valid Postgres address")
	}
	if app.User == pool.Config().ConnConfig.User {
		return errors.New("DATABASE_URL and MIGRATE_DATABASE_URL must have different users: the owner of the tables can read the data of every team")
	}
	if _, err := pool.Exec(ctx, fmt.Sprintf(grants, quote(app.User))); err != nil {
		return fmt.Errorf("grant access to the app role: %w", err)
	}
	return nil
}

// CheckRole returns an error when Postgres would not keep the teams apart for this role.
func (d *Database) CheckRole(ctx context.Context) error {
	var powerful, owner bool
	err := d.pool.QueryRow(ctx, `SELECT
		EXISTS (SELECT FROM pg_roles WHERE (rolsuper OR rolbypassrls) AND pg_has_role(current_user, oid, 'MEMBER')),
		EXISTS (SELECT FROM pg_class WHERE relnamespace = 'public'::regnamespace AND pg_has_role(current_user, relowner, 'MEMBER'))
	`).Scan(&powerful, &owner)
	if err != nil {
		return fmt.Errorf("check database role: %w", err)
	}
	if powerful || owner {
		return errors.New("the user in DATABASE_URL can read the data of every team: use one that is not a superuser, does not own the tables and has no BYPASSRLS")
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
