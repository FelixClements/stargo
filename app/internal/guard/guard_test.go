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

// usedOnlyIn says which files or folders may use something: a name in the standard
// library, or a method or field of this project.
var usedOnlyIn = map[string][]string{
	"os.Getenv":     {"internal/platform/env.go", "internal/testdb/testdb.go"}, // settings go through LoadConfig
	"os.LookupEnv":  {},
	"os.Environ":    {},
	"os.ExpandEnv":  {},
	"slog.Default":  {"internal/jobs/jobs.go"},
	"slog.With":     {},
	"slog.New":      {"cmd/app/"},
	"store.Actor{}": {"internal/api/contract_test.go"}, // only sign-in says who somebody is
	"store.Admin{}": {},
	".conn":         {"internal/store/db_postgres.go"}, // SQL belongs in db/queries
}

// calledOnlyIn is the same for calls of methods.
var calledOnlyIn = map[string][]string{
	"Tx":         {"internal/jobs/jobs.go"},
	"JobDriver":  {"internal/jobs/jobs.go"},
	"SaveSignIn": {"internal/auth/", "internal/testdb/testdb.go"},
	"GetUser":    {"internal/jobs/", "internal/store/users.go"}, // a request already has its actor
	"HandleFunc": {"cmd/app/main.go", "internal/auth/"},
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
			limit(typeName(node), name, node, report)
			limit("."+node.Sel.Name, name, node, report)
			if from, ok := node.X.(*ast.Ident); ok && !tool && from.Name == "fmt" && strings.HasPrefix(node.Sel.Name, "Print") {
				report(node, "write to the log with slog.InfoContext, slog.WarnContext or slog.ErrorContext")
			}
		case *ast.CallExpr:
			if method, ok := node.Fun.(*ast.SelectorExpr); ok {
				checkCall(name, method, node.Args, report)
			}
		case *ast.CompositeLit:
			if len(node.Elts) > 0 {
				limit(typeName(node.Type)+"{}", name, node, report)
			}
		case *ast.AssignStmt:
			for _, value := range node.Rhs {
				if used, ok := value.(*ast.SelectorExpr); ok && used.Sel.Name == "Store" {
					report(used, "call the functions of "+typeName(used)+" directly, without another name for it")
				}
			}
		}
		return true
	})
}

func limit(what, name string, node ast.Node, report func(ast.Node, string)) {
	if places, limited := usedOnlyIn[what]; limited && !isIn(name, places) {
		report(node, "do not use "+strings.Trim(what, ".{}")+" here: "+allowed(places))
	}
}

func isIn(name string, places []string) bool {
	return slices.ContainsFunc(places, func(place string) bool {
		return name == place || strings.HasSuffix(place, "/") && strings.HasPrefix(name, place)
	})
}

func checkCall(name string, method *ast.SelectorExpr, args []ast.Expr, report func(ast.Node, string)) {
	if places, limited := calledOnlyIn[method.Sel.Name]; limited && !isIn(name, places) {
		report(method, "do not use "+method.Sel.Name+" here: "+allowed(places))
	}
	switch method.Sel.Name {
	case "Handle", "HandleFunc":
		if len(args) == 2 && !strings.HasSuffix(name, "_test.go") && !slices.Contains(routes, text(args[0])) {
			report(args[0], "this address is outside the contract: add the operation to spec/")
		}
	case "InTx":
		ast.Inspect(args[len(args)-1], func(node ast.Node) bool {
			if used, ok := node.(*ast.SelectorExpr); ok && (used.Sel.Name == "Store" || used.Sel.Name == "store") && typeName(used) != "store.Store" {
				report(used, "inside InTx, use only the store that the function receives")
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
		if i+1 < len(args) {
			checkLogged(args[i+1], report)
		}
	}
}

var personal = regexp.MustCompile(`(?i)email|password|secret|token|cookie|phone|^name$|^note$|^body$`)

// checkLogged refuses values that hide personal data behind an allowed name.
func checkLogged(value ast.Expr, report func(ast.Node, string)) {
	ast.Inspect(value, func(node ast.Node) bool {
		if part, ok := node.(*ast.SelectorExpr); ok && personal.MatchString(part.Sel.Name) {
			report(part, part.Sel.Name+" may not be in the log: it is personal data or a secret")
		}
		return true
	})
}

// Job arguments stay in the database after the job. IDs are safe; the job looks up the rest.
func TestJobArguments(t *testing.T) {
	structs := map[string]*ast.StructType{}
	kinds := []string{}
	for _, path := range files(t, "internal/jobs/*.go") {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.TypeSpec:
				if fields, ok := node.Type.(*ast.StructType); ok {
					structs[node.Name.Name] = fields
				}
			case *ast.FuncDecl:
				if node.Name.Name == "Kind" && node.Recv != nil {
					kinds = append(kinds, typeName(node.Recv.List[0].Type))
				}
			}
			return true
		})
	}
	for _, kind := range kinds {
		fields, ok := structs[kind]
		if !ok {
			t.Errorf("job %s: the arguments must be a struct in internal/jobs, and Kind must not have a pointer", kind)
			continue
		}
		for _, field := range fields.Fields.List {
			if !slices.Contains([]string{"uuid.UUID", "time.Time", "int", "int32", "int64", "bool"}, typeName(field.Type)) {
				t.Errorf("job %s: job arguments are IDs, numbers and times, without personal data: look up the rest in the job", kind)
			}
		}
	}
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

// Every query is limited to one owner. The exceptions are visible: `-- for administrators`,
// or `-- all users: <reason>`, in the line below the name.
func TestQueriesAreLimitedToOwner(t *testing.T) {
	store := all(t, "internal/store/*.go")
	for _, query := range regexp.MustCompile(`(?m)^-- name: `).Split(all(t, "db/queries/*.sql"), -1)[1:] {
		name := strings.Fields(query)[0]
		switch {
		case strings.Contains(query, "\n-- for administrators\n"):
			for _, function := range regexp.MustCompile(`(?m)^func `).Split(store, -1) {
				if strings.Contains(function, "s.q."+name+"(") && !regexp.MustCompile(`^.*\bAdmin[,)]`).MatchString(function) {
					t.Errorf("query %s is for administrators: the store function that uses it must receive an Admin", name)
				}
			}
		case regexp.MustCompile(`\n-- all users: .{20,}\n`).MatchString(query):
		default:
			if problem := unlimited(regexp.MustCompile(`(?m)--.*$`).ReplaceAllString(query, "")); problem != "" {
				t.Errorf("query %s can reach records of every user: %s", name, problem)
			}
		}
	}
}

var (
	innermost   = regexp.MustCompile(`\([^()]*\)`)
	readsTable  = regexp.MustCompile(`(?i)\bFROM\s+\w|\bUPDATE\s+\w`)
	ownerFilter = regexp.MustCompile(`(?i)(?:\bWHERE|\bAND|\bON)\s+(?:\w+\.)?owner_id = @owner_id\b`)
)

// unlimited says why a query is not limited to one owner. It checks from the inside to the
// outside, so that each part between parentheses is judged alone.
func unlimited(sql string) string {
	if insert := regexp.MustCompile(`(?i)\bINSERT\s+INTO\b`); insert.MatchString(sql) {
		if !regexp.MustCompile(`@owner_id\b`).MatchString(sql) {
			return "store the owner with @owner_id"
		}
		if update := regexp.MustCompile(`(?is)\bON\s+CONFLICT\b(.*)\bDO\s+UPDATE\b(.*)`).FindStringSubmatch(sql); update != nil &&
			!strings.Contains(update[1], "owner_id") && !ownerFilter.MatchString(update[2]) {
			return "ON CONFLICT can change the record of another user: add `WHERE owner_id = @owner_id`"
		}
		sql = regexp.MustCompile(`(?is)\bON\s+CONFLICT\b.*`).ReplaceAllString(sql, "")
	}
	for {
		part := innermost.FindString(sql)
		if part == "" {
			break
		}
		if problem := unlimitedPart(strings.Trim(part, "()")); problem != "" {
			return problem
		}
		sql = strings.Replace(sql, part, " ", 1)
	}
	return unlimitedPart(sql)
}

func unlimitedPart(sql string) string {
	for _, part := range regexp.MustCompile(`(?i)\b(?:UNION(?:\s+ALL)?|INTERSECT|EXCEPT)\b`).Split(sql, -1) {
		switch {
		case !readsTable.MatchString(part):
		case !ownerFilter.MatchString(part):
			return "add `owner_id = @owner_id` to each part that reads a table"
		case regexp.MustCompile(`(?i)\bOR\b`).MatchString(part):
			return "OR can undo the limit to one owner: put the conditions with OR between parentheses"
		}
	}
	return ""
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
	for _, pattern := range []string{"cmd/*/*.go", "internal/*/*.go"} {
		for _, setting := range regexp.MustCompile(`env\.\w+\("([A-Z][A-Z0-9_]+)"`).FindAllStringSubmatch(all(t, pattern), -1) {
			if setting[1] == "ADDR" { // inside the container, the standard port is right
				continue
			}
			if !regexp.MustCompile(`\b` + setting[1] + `\b`).MatchString(production) {
				t.Errorf("setting %s: add it to compose.yaml and to .env.example", setting[1])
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
