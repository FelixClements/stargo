package store

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Each table has one owning file in db/queries, named in its first line. Only
// that file may change the table. Reading it from other files is fine.
func TestOnlyOwnersChangeTables(t *testing.T) {
	created := regexp.MustCompile(`(?i)CREATE TABLE (?:IF NOT EXISTS )?(\w+)`)
	owns := regexp.MustCompile(`(?m)^-- owns: ([\w, ]+)$`)
	comments := regexp.MustCompile(`(?m)--.*$`)
	changes := regexp.MustCompile(`(?i)(?:INSERT\s+INTO|UPDATE|DELETE\s+FROM|MERGE\s+INTO|TRUNCATE(?:\s+TABLE)?)\s+(?:ONLY\s+)?(\w+)`)

	owner := map[string]string{}
	queries := map[string]string{}
	for _, path := range files(t, "../../db/queries/*.sql") {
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
	for _, path := range files(t, "../../db/migrations/*.sql") {
		for _, match := range created.FindAllStringSubmatch(read(t, path), -1) {
			if owner[match[1]] == "" {
				t.Errorf("table %s has no owner: add it to `-- owns:` in one file in db/queries", match[1])
			}
		}
	}
	for file, content := range queries {
		// The UPDATE in ON CONFLICT DO UPDATE SET is not followed by a table.
		content = regexp.MustCompile(`(?i)DO\s+UPDATE\s+SET`).ReplaceAllString(content, "")
		for _, match := range changes.FindAllStringSubmatch(content, -1) {
			if owner[match[1]] != file {
				t.Errorf("%s changes table %s, which belongs to %s: call a function of its owner in internal/store", file, match[1], owner[match[1]])
			}
		}
	}
}

func files(t *testing.T, pattern string) []string {
	t.Helper()
	paths, err := filepath.Glob(pattern)
	if err != nil || len(paths) == 0 {
		t.Fatalf("no files match %s", pattern)
	}
	return paths
}

func read(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}
