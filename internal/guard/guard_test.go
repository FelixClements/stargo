// Package guard has the few rules that neither the database, nor the compiler, nor a standard
// linter knows. When a rule stops you, change your code. A change here needs the approval of the user.
package guard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const root = "../.."

var silencers = regexp.MustCompile(`lint:ignore|//\s*nolint|exhaustruct:ignore|#nosec|@ts-(ignore|nocheck|expect-error)|(ox|es)lint-disable|\b(it|test|describe)\.(skip|only|todo|fixme|fails)\b`)

func TestCode(t *testing.T) {
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if slices.Contains([]string{"node_modules", "gen", "dist", "bin", "guard", "tsp-output"}, entry.Name()) || isQueries(path) {
				return filepath.SkipDir
			}
			return nil
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		if strings.Contains(name, ".gen.") || !regexp.MustCompile(`\.(go|tsx?|js|tsp)$`).MatchString(name) {
			return nil
		}
		content := read(t, path)
		for i, line := range strings.Split(content, "\n") {
			if found := silencers.FindString(line); found != "" {
				t.Errorf("%s:%d: %q switches a check off: fix the cause instead", name, i+1, found)
			}
		}
		if strings.HasSuffix(name, ".go") {
			checkGo(t, name, content)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

var personal = regexp.MustCompile(`(?i)email|password|secret|token|cookie|phone|^name$|^note$|^body$`)

// checkGo refuses personal data in the log behind an allowed name, such as "error", user.Email.
func checkGo(t *testing.T, name, content string) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, name, content, 0)
	if err != nil {
		t.Error(err)
		return
	}
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		method, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if from, ok := method.X.(*ast.Ident); !ok || from.Name != "slog" {
			return true
		}
		ast.Inspect(call, func(node ast.Node) bool {
			if part, ok := node.(*ast.SelectorExpr); ok && personal.MatchString(part.Sel.Name) {
				t.Errorf("%s: %s may not be in the log: it is personal data or a secret", files.Position(part.Pos()), part.Sel.Name)
			}
			return true
		})
		return true
	})
}

// A migration that loses data, or stops halfway on a table with data, says why that is safe.
func TestRiskyMigrations(t *testing.T) {
	risky := regexp.MustCompile(`(?i)\bDROP (TABLE|COLUMN|INDEX|CONSTRAINT)\b|\bRENAME\b|\bTRUNCATE\b|\bDELETE FROM\b|^\s*UPDATE\b|\bCREATE UNIQUE INDEX\b`)
	riskyChange := regexp.MustCompile(`(?i)\bSET NOT NULL\b|\bADD CONSTRAINT\b|\bUNIQUE\b|\bCHECK\b|\bALTER (COLUMN )?\w+ (SET DATA )?TYPE\b`)
	created := regexp.MustCompile(`(?i)\bCREATE TABLE (?:IF NOT EXISTS )?(\w+)`)
	target := regexp.MustCompile(`(?i)\b(?:ALTER TABLE (?:IF EXISTS )?(?:ONLY )?|\sON |UPDATE )(\w+)`)
	for _, path := range files(t, "db/migrations/*.sql") {
		up, _, _ := strings.Cut(read(t, path), "-- +goose Down")
		if regexp.MustCompile(`(?m)^-- risky: .{20,}$`).MatchString(up) {
			continue
		}
		up = regexp.MustCompile(`(?m)--.*$`).ReplaceAllString(up, "")
		empty := map[string]bool{} // new tables have no data yet
		for _, table := range created.FindAllStringSubmatch(up, -1) {
			empty[table[1]] = true
		}
		for _, statement := range strings.Split(up, ";") {
			if table := target.FindStringSubmatch(statement); created.MatchString(statement) || table != nil && empty[table[1]] {
				continue
			}
			found := strings.TrimSpace(risky.FindString(statement))
			if regexp.MustCompile(`(?i)\bALTER TABLE\b`).MatchString(statement) {
				if change := riskyChange.FindString(statement); change != "" {
					found = change
				}
				for _, column := range regexp.MustCompile(`(?i)\bADD (?:COLUMN )?[^,]*\bNOT NULL\b[^,]*`).FindAllString(statement, -1) {
					if !regexp.MustCompile(`(?i)\bDEFAULT\b`).MatchString(column) {
						found = "NOT NULL without DEFAULT"
					}
				}
			}
			if found != "" {
				t.Errorf("%s: %s can lose data or fail on a table with data. Find a safe way, or add a line `-- risky: <why this is safe>`", filepath.Base(path), found)
			}
		}
	}
}

// A setting that production does not pass on has no effect there.
func TestSettingsReachProduction(t *testing.T) {
	production := all(t, "compose.yaml") + all(t, "Dockerfile")
	for _, path := range goFiles(t) {
		for _, setting := range regexp.MustCompile(`env\.\w+\("([A-Z][A-Z0-9_]+)"`).FindAllStringSubmatch(read(t, path), -1) {
			if setting[1] == "ADDR" { // inside the container, the standard port is right
				continue
			}
			if !regexp.MustCompile(`\b` + setting[1] + `\b`).MatchString(production) {
				t.Errorf("setting %s: add it to compose.yaml and to .env.example", setting[1])
			}
		}
	}
}

// queryFiles are the queries of core and of the features.
const queryFiles = "internal/*/*/*.sql"

// isQueries recognises the folders with generated Go code for queries.
func isQueries(path string) bool {
	return strings.HasSuffix(filepath.ToSlash(path), "/internal/queries")
}

// goFiles returns the code of the app that people write, without tests.
func goFiles(t *testing.T) []string {
	t.Helper()
	var paths []string
	for _, folder := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, folder), func(path string, entry fs.DirEntry, err error) error {
			if err == nil && entry.IsDir() && (entry.Name() == "gen" || isQueries(path)) {
				return filepath.SkipDir
			}
			if err == nil && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
				paths = append(paths, path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return paths
}

func files(t *testing.T, pattern string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(root, pattern))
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

func all(t *testing.T, pattern string) string {
	t.Helper()
	var content strings.Builder
	for _, path := range files(t, pattern) {
		content.WriteString(read(t, path) + "\n")
	}
	return content.String()
}
