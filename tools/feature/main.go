// Command feature creates the starting files of a new feature: a working list
// with one text field, shared by a team, with tests. Run it with `make feature NAME=invoices`.
package main

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"
)

//go:embed files/*
var files embed.FS

type feature struct {
	Table      string // invoice_lines
	Path       string // invoice-lines
	Package    string // invoicelines
	Type       string // InvoiceLine
	Types      string // InvoiceLines
	Var        string // invoiceLine
	Vars       string // invoiceLines
	Label      string // Invoice lines
	LabelOne   string // invoice line
	Migration  string // 00003
	NavigateAt int
}

func main() {
	if len(os.Args) != 2 {
		fail(errors.New("usage: make feature NAME=invoices"))
	}
	if err := create(os.Args[1]); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

func create(name string) error {
	f, err := describe(name)
	if err != nil {
		return err
	}
	folder := "internal/features/" + f.Package + "/"
	targets := map[string]string{
		"contract.tsp":      folder + f.Package + ".tsp",
		"queries.sql":       folder + f.Package + ".sql",
		"store.go.txt":      folder + "store.go",
		"handlers.go.txt":   folder + "handlers.go",
		"rules.go.txt":      folder + "rules.go",
		"rules_test.go.txt": folder + "rules_test.go",
		"test.go.txt":       folder + f.Package + "_test.go",
		"migration.sql":     "db/migrations/" + f.Migration + "_" + f.Table + ".sql",
		"queries.ts.txt":    "web/src/features/" + f.Path + "/queries.ts",
		"page.tsx.txt":      "web/src/features/" + f.Path + "/" + f.Path + "-page.tsx",
		"route.tsx.txt":     "web/src/routes/t/$teamId/" + f.Path + ".tsx",
		"e2e.ts.txt":        "e2e/" + f.Path + ".spec.ts",
	}
	// Check everything before writing anything.
	written := map[string][]byte{}
	for source, target := range targets {
		if _, err := os.Stat(target); err == nil {
			return fmt.Errorf("%s already exists; this command never changes an existing feature", target)
		}
		// [[ ]] because TypeScript and TypeSpec use {{ }} themselves.
		parsed, err := template.New(source).Delims("[[", "]]").Option("missingkey=error").ParseFS(files, "files/"+source)
		if err != nil {
			return err
		}
		var content bytes.Buffer
		if err := parsed.Execute(&content, f); err != nil {
			return err
		}
		written[target] = content.Bytes()
	}
	if err := connect(f, written); err != nil {
		return err
	}

	paths := make([]string, 0, len(written))
	for path, content := range written {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			return err
		}
		paths = append(paths, path)
	}
	slices.Sort(paths)
	fmt.Println("Created or changed:\n  " + strings.Join(paths, "\n  "))
	return nil
}

func describe(name string) (feature, error) {
	if !regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`).MatchString(name) || len(name) > 40 {
		return feature{}, errors.New("NAME must be a plural in lower case, such as invoices or invoice-lines")
	}
	one := singular(name)
	if one == name || regexp.MustCompile(`(us|is)$`).MatchString(name) {
		return feature{}, fmt.Errorf("NAME must be a plural: %q is not, or cannot be turned into its singular", name)
	}
	migrations, err := filepath.Glob("db/migrations/*.sql")
	if err != nil || len(migrations) == 0 {
		return feature{}, errors.New("run this command in the main folder of the app")
	}
	slices.Sort(migrations)
	last, err := strconv.Atoi(strings.SplitN(filepath.Base(migrations[len(migrations)-1]), "_", 2)[0])
	if err != nil {
		return feature{}, fmt.Errorf("read number of last migration: %w", err)
	}
	label := strings.ReplaceAll(name, "-", " ")
	return feature{
		Table: strings.ReplaceAll(name, "-", "_"), Path: name, Package: strings.ReplaceAll(name, "-", ""),
		Type: camel(one), Types: camel(name), Var: lowerFirst(camel(one)), Vars: lowerFirst(camel(name)),
		Label: strings.ToUpper(label[:1]) + label[1:], LabelOne: strings.ReplaceAll(one, "-", " "),
		Migration: fmt.Sprintf("%05d", last+1), NavigateAt: (last + 1) * 10,
	}, nil
}

func singular(name string) string {
	switch {
	case strings.HasSuffix(name, "ss"):
		return name
	case regexp.MustCompile(`(status|alias|bus)es$`).MatchString(name):
		return strings.TrimSuffix(name, "es")
	case strings.HasSuffix(name, "ies") && len(name) > 4:
		return strings.TrimSuffix(name, "ies") + "y"
	case strings.HasSuffix(name, "sses"), strings.HasSuffix(name, "xes"), strings.HasSuffix(name, "ches"), strings.HasSuffix(name, "shes"):
		return strings.TrimSuffix(name, "es")
	}
	return strings.TrimSuffix(name, "s")
}

func camel(name string) string {
	var result strings.Builder
	for part := range strings.SplitSeq(name, "-") {
		result.WriteString(strings.ToUpper(part[:1]) + part[1:])
	}
	return result.String()
}

func lowerFirst(name string) string { return strings.ToLower(name[:1]) + name[1:] }

// connect adds the feature to the files that name every feature.
func connect(f feature, written map[string][]byte) error {
	const app = "internal/app/features.go"
	for _, change := range []struct{ path, before, line string }{
		{"spec/main.tsp", "\n\nusing Http;", `import "../internal/features/` + f.Package + "/" + f.Package + `.tsp";`},
		{app, "\n)\n", "\t\"example.com/myapp/internal/features/" + f.Package + `"`},
		{app, "\n}\n\n// Only core", "\t" + f.Package + "." + f.Types},
		{app, "\n\t}\n}", "\t\t" + f.Types + ": " + f.Package + "." + f.Types + "{},"},
	} {
		content := written[change.path]
		if content == nil {
			var err error
			if content, err = os.ReadFile(change.path); err != nil {
				return err
			}
		}
		if !bytes.Contains(content, []byte(change.before)) {
			return fmt.Errorf("%s has another form than this command knows: undo your changes there, or add the feature by hand", change.path)
		}
		written[change.path] = bytes.Replace(content, []byte(change.before), []byte("\n"+change.line+change.before), 1)
	}
	var err error
	if written[app], err = format.Source(written[app]); err != nil {
		return err
	}
	queries, err := os.ReadFile("sqlc.yaml")
	if err != nil {
		return err
	}
	line := fmt.Sprintf("  - { <<: *package, queries: internal/features/%[1]s, gen: { go: { <<: *go, out: internal/features/%[1]s/internal/queries } } }\n", f.Package)
	written["sqlc.yaml"] = append(queries, line...)
	return nil
}
