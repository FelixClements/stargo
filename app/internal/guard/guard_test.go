// Package guard checks the rules of this project that the compiler and the
// linters do not know. When a rule stops you, change your code. The lists here
// decide what is safe: a change to them needs the approval of the user.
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
	"strconv"
	"strings"
	"testing"
)

const root = "../.."

// onlyIn says which folders may import a package.
var onlyIn = map[string][]string{
	"example.com/myapp/internal/store/gen": {"internal/store"},
	"github.com/jackc/pgx":                 {"internal/store", "internal/testdb"},
	"database/sql":                         {"internal/store"},
	"log":                                  {},
}

// usedOnlyIn says which files may use a function, method or field.
var usedOnlyIn = map[string][]string{
	"Getenv":     {"internal/platform/env.go", "internal/testdb/testdb.go"}, // settings go through LoadConfig
	"LookupEnv":  {},
	"Environ":    {},
	"conn":       {"internal/store/db_postgres.go"}, // SQL belongs in db/queries
	"Tx":         {"internal/store/db_postgres.go", "internal/jobs/jobs.go"},
	"JobDriver":  {"internal/jobs/jobs.go"},
	"HandleFunc": {"cmd/app/main.go", "internal/auth/oidc.go", "internal/auth/auth_test.go"},
	"Handle":     {"cmd/app/main.go"},
	"Skip":       {}, // a skipped test proves nothing
	"Skipf":      {},
	"SkipNow":    {},
}

// routes are the addresses outside the contract. All others belong in spec/.
var routes = []string{"/api/", "/auth/", "/", "GET /healthz", "GET /readyz", "GET /auth/login", "GET /auth/callback", "POST /auth/logout"}

// logged are the names of the values that may be in the log. Personal data and secrets may not.
var logged = []string{"addr", "admin", "bytes", "cause", "count", "error", "file", "ip", "method", "ms", "path", "request_id", "status", "user_id"}

var silencers = regexp.MustCompile(`lint:ignore|//\s*nolint|exhaustruct:ignore|#nosec|@ts-(ignore|nocheck|expect-error)|(ox|es)lint-disable|\b(it|test|describe)\.(skip|only|todo|fixme|fails)\b`)

func TestCode(t *testing.T) {
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if slices.Contains([]string{"node_modules", "gen", "dist", "bin", "guard", "tsp-output"}, entry.Name()) {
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

func checkGo(t *testing.T, name, content string) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, name, content, 0)
	if err != nil {
		t.Error(err)
		return
	}
	report := func(node ast.Node, message string) { t.Errorf("%s: %s", files.Position(node.Pos()), message) }
	for _, spec := range file.Imports {
		path := text(spec.Path)
		for limited, folders := range onlyIn {
			if (path == limited || strings.HasPrefix(path, limited+"/") && limited != "log") && !slices.Contains(folders, filepath.ToSlash(filepath.Dir(name))) {
				report(spec, "do not import "+path+" here: "+allowed(folders))
			}
		}
	}
	tool := strings.HasPrefix(name, "cmd/") || strings.HasPrefix(name, "tools/")
	ast.Inspect(file, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.SelectorExpr:
			if places, limited := usedOnlyIn[node.Sel.Name]; limited && !slices.Contains(places, name) {
				report(node, "do not use "+node.Sel.Name+" here: "+allowed(places))
			}
			if from, ok := node.X.(*ast.Ident); ok && !tool && (from.Name == "fmt" && strings.HasPrefix(node.Sel.Name, "Print") || from.Name == "slog" && node.Sel.Name == "With") {
				report(node, "write to the log with slog.InfoContext, slog.WarnContext or slog.ErrorContext")
			}
		case *ast.CallExpr:
			if method, ok := node.Fun.(*ast.SelectorExpr); ok {
				checkCall(name, method, node.Args, report)
			}
		case *ast.FuncDecl:
			if node.Name.Name == "Kind" && node.Recv != nil && strings.HasPrefix(name, "internal/jobs/") {
				checkJob(file, node, report)
			}
		}
		return true
	})
}

func checkCall(name string, method *ast.SelectorExpr, args []ast.Expr, report func(ast.Node, string)) {
	switch method.Sel.Name {
	case "Handle", "HandleFunc":
		if receiver, ok := method.X.(*ast.Ident); ok && receiver.Name == "mux" && !strings.HasSuffix(name, "_test.go") && !slices.Contains(routes, text(args[0])) {
			report(args[0], "this address is outside the contract: add the operation to spec/")
		}
	case "InTx":
		ast.Inspect(args[1], func(node ast.Node) bool {
			if used, ok := node.(*ast.SelectorExpr); ok && used.Sel.Name == "Store" {
				if from, ok := used.X.(*ast.Ident); ok && from.Name == "s" {
					report(used, "inside InTx, use only the store that the function receives")
				}
			}
			return true
		})
	}
	if from, ok := method.X.(*ast.Ident); !ok || from.Name != "slog" {
		return
	}
	first := map[string]int{"Debug": 1, "Info": 1, "Warn": 1, "Error": 1, "DebugContext": 2, "InfoContext": 2, "WarnContext": 2, "ErrorContext": 2, "Log": 3}[method.Sel.Name]
	if first == 0 {
		return
	}
	if text(args[first-1]) == "" {
		report(args[first-1], "the log message must be a fixed text")
	}
	for i := first; i < len(args); i += 2 {
		if !slices.Contains(logged, text(args[i])) {
			report(args[i], "this value is not on the list of what may be logged: personal data and secrets may not")
		}
	}
}

// Job arguments stay in the database after the job. IDs are safe; the job looks up the rest.
func checkJob(file *ast.File, kind *ast.FuncDecl, report func(ast.Node, string)) {
	receiver, ok := kind.Recv.List[0].Type.(*ast.Ident)
	if !ok {
		report(kind, "use a value as the receiver of Kind")
		return
	}
	ast.Inspect(file, func(node ast.Node) bool {
		if spec, ok := node.(*ast.TypeSpec); ok && spec.Name.Name == receiver.Name {
			fields, ok := spec.Type.(*ast.StructType)
			if !ok {
				report(spec, "job arguments must be a struct")
				return false
			}
			for _, field := range fields.Fields.List {
				if kind := typeName(field.Type); !slices.Contains([]string{"uuid.UUID", "time.Time", "int", "int32", "int64", "bool"}, kind) {
					report(field, "job arguments are IDs, numbers and times, without personal data: look up the rest in the job")
				}
			}
		}
		return true
	})
}

func typeName(node ast.Expr) string {
	switch node := node.(type) {
	case *ast.Ident:
		return node.Name
	case *ast.SelectorExpr:
		return typeName(node.X) + "." + node.Sel.Name
	}
	return ""
}

// text returns the content of a fixed text, and nothing for everything else.
func text(node ast.Expr) string {
	literal, ok := node.(*ast.BasicLit)
	if !ok {
		return ""
	}
	value, err := strconv.Unquote(literal.Value)
	if err != nil {
		return ""
	}
	return value
}

func allowed(places []string) string {
	if len(places) == 0 {
		return "it is not allowed in this project"
	}
	return "only in " + strings.Join(places, ", ")
}

// Every query on a table with an owner_id is limited to one owner. The exceptions are
// visible: `-- for administrators`, or `-- all users: <reason>`, below the name.
func TestQueriesAreLimitedToOwner(t *testing.T) {
	owned := map[string]bool{}
	for _, table := range regexp.MustCompile(`(?s)CREATE TABLE (?:IF NOT EXISTS )?(\w+) \((.*?)\n\);`).FindAllStringSubmatch(all(t, "db/migrations/*.sql"), -1) {
		owned[table[1]] = regexp.MustCompile(`\bowner_id\b`).MatchString(table[2])
	}
	store := all(t, "internal/store/*.go")
	limited := regexp.MustCompile(`(?i)\bowner_id = @owner_id\b|INSERT INTO [^;]*@owner_id\b`)
	for _, query := range regexp.MustCompile(`(?m)^-- name: `).Split(all(t, "db/queries/*.sql"), -1)[1:] {
		name := strings.Fields(query)[0]
		sql := regexp.MustCompile(`(?m)--.*$`).ReplaceAllString(query, "")
		touches := false
		for _, table := range regexp.MustCompile(`(?i)\b(?:FROM|JOIN|UPDATE|INTO)\s+(\w+)`).FindAllStringSubmatch(sql, -1) {
			touches = touches || owned[table[1]]
		}
		switch {
		case !touches || limited.MatchString(sql):
		case strings.Contains(query, "\n-- for administrators\n"):
			for _, function := range regexp.MustCompile(`(?m)^func `).Split(store, -1) {
				if strings.Contains(function, "s.q."+name+"(") && !strings.Contains(strings.SplitN(function, "\n", 2)[0], " Admin,") {
					t.Errorf("query %s is for administrators: the store function that uses it must receive an Admin", name)
				}
			}
		case regexp.MustCompile(`\n-- all users: .{20,}\n`).MatchString(query):
		default:
			t.Errorf("query %s reaches records of every user: add `owner_id = @owner_id`", name)
		}
	}
}

// The tool that finds unused code does not see unused methods, so this looks for the
// queries and store functions of features. store.go and db_postgres.go are for all features.
func TestStoreIsUsed(t *testing.T) {
	store := all(t, "internal/store/*.go")
	for _, query := range regexp.MustCompile(`(?m)^-- name: (\w+)`).FindAllStringSubmatch(all(t, "db/queries/*.sql"), -1) {
		if !strings.Contains(store, "s.q."+query[1]+"(") {
			t.Errorf("query %s is not used in internal/store: remove it", query[1])
		}
	}
	code := ""
	for _, pattern := range []string{"cmd/*/*.go", "internal/*/*.go"} {
		for _, path := range files(t, pattern) {
			if !strings.HasSuffix(path, "_test.go") {
				code += read(t, path)
			}
		}
	}
	for _, path := range files(t, "internal/store/*.go") {
		if name := filepath.Base(path); name == "store.go" || name == "db_postgres.go" || strings.HasSuffix(name, "_test.go") {
			continue
		}
		for _, method := range regexp.MustCompile(`(?m)^func \(s \*Store\) (\w+)\(`).FindAllStringSubmatch(read(t, path), -1) {
			if !regexp.MustCompile(`\w\.` + method[1] + `\b`).MatchString(strings.ReplaceAll(code, "s.q.", "")) {
				t.Errorf("%s: nothing uses the store function %s: remove it", filepath.Base(path), method[1])
			}
		}
	}
}

// A migration that loses data or stops halfway on a table with data says why that is safe.
func TestRiskyMigrations(t *testing.T) {
	risky := regexp.MustCompile(`(?i)\bDROP (TABLE|COLUMN|INDEX|CONSTRAINT)\b|\bRENAME\b|\bTRUNCATE\b|\bDELETE FROM\b|\b(SET DATA )?TYPE\b`)
	required := regexp.MustCompile(`(?i)\bADD (COLUMN )?.*\bNOT NULL\b`)
	for _, path := range files(t, "db/migrations/*.sql") {
		up, _, _ := strings.Cut(read(t, path), "-- +goose Down")
		if regexp.MustCompile(`(?m)^-- risky: .{20,}$`).MatchString(up) {
			continue
		}
		for _, statement := range strings.Split(regexp.MustCompile(`(?m)--.*$`).ReplaceAllString(up, ""), ";") {
			found := risky.FindString(statement)
			if required.MatchString(statement) && !regexp.MustCompile(`(?i)\bDEFAULT\b`).MatchString(statement) {
				found = "NOT NULL without DEFAULT"
			}
			if found != "" {
				t.Errorf("%s: %s can lose data or fail on a table with data. Find a safe way, or add a line `-- risky: <why this is safe>`", filepath.Base(path), found)
			}
		}
	}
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
