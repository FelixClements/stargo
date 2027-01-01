package db

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"

	files "example.com/myapp/db"
)

// checkGoingBack stops a version of the app that is older than a risky migration, unless somebody
// wants it anyway. Such a version does not have that migration. So every version leaves the
// `-- risky:` lines of its migrations in the database, as the comment of the table that goose keeps.
func checkGoingBack(ctx context.Context, pool *pgxpool.Pool, provider *goose.Provider, anyway bool) error {
	current, err := provider.GetDBVersion(ctx)
	if err != nil {
		return err
	}
	sources := provider.ListSources()
	newest := sources[len(sources)-1].Version
	if current <= newest {
		var risky []string
		for _, source := range sources {
			text, err := files.Migrations.ReadFile("migrations/" + source.Path)
			if err != nil {
				return err
			}
			for line := range strings.Lines(string(text)) {
				if reason, ok := strings.CutPrefix(line, "-- risky: "); ok {
					risky = append(risky, fmt.Sprintf("%05d %s", source.Version, strings.TrimSpace(reason)))
				}
			}
		}
		return writeRisky(ctx, pool, risky)
	}

	var text string
	if err := pool.QueryRow(ctx, "SELECT coalesce(obj_description('goose_db_version'::regclass), '')").Scan(&text); err != nil {
		return err
	}
	var before, after []string
	for _, line := range strings.Split(text, "\n") {
		if line[:min(5, len(line))] > fmt.Sprintf("%05d", newest) {
			after = append(after, line)
		} else {
			before = append(before, line)
		}
	}
	if len(after) > 0 && !anyway {
		return fmt.Errorf("a newer version of the app changed the database in a way that this version may not work with. See \"Going back\" in docs/production.md. The changes: %s", strings.Join(after, "; "))
	}
	return writeRisky(ctx, pool, before)
}

func writeRisky(ctx context.Context, pool *pgxpool.Pool, lines []string) error {
	_, err := pool.Exec(ctx, "COMMENT ON TABLE goose_db_version IS "+quote(strings.Join(lines, "\n")))
	return err
}

func quote(text string) string { return "'" + strings.ReplaceAll(text, "'", "''") + "'" }
