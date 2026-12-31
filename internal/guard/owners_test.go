package guard

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Each table has one owning .sql file, next to the code of the feature, named in its first line. Only
// that file may change the table. Reading it from other files is fine.
func TestOnlyOwnersChangeTables(t *testing.T) {
	created := regexp.MustCompile(`(?i)CREATE TABLE (?:IF NOT EXISTS )?(\w+)`)
	owns := regexp.MustCompile(`(?m)^-- owns: ([\w, ]+)$`)
	comments := regexp.MustCompile(`(?m)--.*$`)
	changes := regexp.MustCompile(`(?i)(?:INSERT\s+INTO|UPDATE|DELETE\s+FROM|MERGE\s+INTO|TRUNCATE(?:\s+TABLE)?)\s+(?:ONLY\s+)?(\w+)`)

	owner := map[string]string{}
	queries := map[string]string{}
	for _, path := range files(t, queryFiles) {
		content := read(t, path)
		file := filepath.Base(path)
		match := owns.FindStringSubmatch(content)
		if match == nil {
			t.Errorf("%s: start the file with `-- owns: <table>`", file)
			continue
		}
		for table := range strings.SplitSeq(match[1], ",") {
			table = strings.TrimSpace(table)
			if owner[table] != "" {
				t.Errorf("table %s has two owners: %s and %s", table, owner[table], file)
			}
			owner[table] = file
		}
		queries[file] = comments.ReplaceAllString(content, "")
	}
	for _, path := range files(t, "db/migrations/*.sql") {
		for _, match := range created.FindAllStringSubmatch(read(t, path), -1) {
			if owner[match[1]] == "" {
				t.Errorf("table %s has no owner: add it to `-- owns:` in the .sql file of one feature", match[1])
			}
		}
	}
	for file, content := range queries {
		// The UPDATE in ON CONFLICT DO UPDATE SET and in FOR UPDATE SKIP LOCKED is not followed by a table.
		content = regexp.MustCompile(`(?i)DO\s+UPDATE\s+SET|FOR\s+UPDATE\s+SKIP\s+LOCKED`).ReplaceAllString(content, "")
		for _, match := range changes.FindAllStringSubmatch(content, -1) {
			if owner[match[1]] != file {
				t.Errorf("%s changes table %s, which belongs to %s: call a function of that feature", file, match[1], owner[match[1]])
			}
		}
	}
}
