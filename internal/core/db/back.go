package db

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"

	files "example.com/myapp/db"
)

// checkGoingBack stops a version of the app that is older than a risky migration, unless somebody
// wants it anyway. Such a version does not have that migration. So every version leaves the
// `-- risky:` lines of its migrations in the database, as the comment of the table that goose keeps.
// The line "anyway 12" before them says that somebody started the version whose newest migration is 12.
// That version may then start again, but not one that is even older.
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
	var risky, changes []string
	started := int64(math.MaxInt64)
	for line := range strings.SplitSeq(text, "\n") {
		if _, err := fmt.Sscanf(line, "anyway %d", &started); err == nil {
			continue
		}
		risky = append(risky, line)
		// One that failed has left its line too, but it changed nothing.
		var number int64
		if _, err := fmt.Sscanf(line, "%d", &number); err == nil && newest < number && number <= current {
			changes = append(changes, line)
		}
	}
	if len(changes) == 0 || newest >= started {
		return nil
	}
	problem := fmt.Errorf("a newer version of the app changed the database in a way that this version may not work with. See \"Going back\" in docs/production.md. The changes: %s", strings.Join(changes, "; "))
	if !anyway {
		return problem
	}
	slog.WarnContext(ctx, "this version starts anyway", "cause", problem)
	return writeRisky(ctx, pool, append([]string{fmt.Sprintf("anyway %05d", newest)}, risky...))
}

func writeRisky(ctx context.Context, pool *pgxpool.Pool, lines []string) error {
	_, err := pool.Exec(ctx, "COMMENT ON TABLE goose_db_version IS "+quote(strings.Join(lines, "\n")))
	return err
}

func quote(text string) string { return "'" + strings.ReplaceAll(text, "'", "''") + "'" }
