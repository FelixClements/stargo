package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Env reads settings from environment variables. It collects every problem, so
// that one start shows all missing settings at once. For secrets in files, set
// NAME_FILE to a path instead of setting NAME.
type Env struct {
	lookup func(string) string
	errs   []error
}

// NewEnv also reads the file app.env next to the program, if there is one. An
// installation without Docker keeps its settings there. Environment variables
// win over that file.
func NewEnv() *Env {
	env := &Env{lookup: os.Getenv}
	program, err := os.Executable()
	if err != nil {
		return env
	}
	settings, err := readSettings(filepath.Join(filepath.Dir(program), "app.env"))
	if err != nil {
		env.Fail("app.env", "cannot be read: "+err.Error())
	}
	env.lookup = func(name string) string {
		if value := os.Getenv(name); value != "" {
			return value
		}
		return settings[name]
	}
	return env
}

// readSettings reads lines of the form NAME=value. A missing file has no settings.
func readSettings(path string) (map[string]string, error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	settings := map[string]string{}
	// Some Windows editors put an invisible mark at the start of the file.
	for line := range strings.Lines(strings.TrimPrefix(string(content), "\ufeff")) {
		name, value, found := strings.Cut(strings.TrimSpace(line), "=")
		if !found || strings.HasPrefix(name, "#") {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
			value = value[1 : len(value)-1]
		}
		settings[strings.TrimSpace(name)] = value
	}
	return settings, nil
}

// Optional returns the setting, or fallback when it is not set.
func (e *Env) Optional(name, fallback string) string {
	value := e.lookup(name)
	if path := e.lookup(name + "_FILE"); value == "" && path != "" {
		content, err := os.ReadFile(path)
		if err != nil {
			e.Fail(name+"_FILE", err.Error())
		}
		value = strings.TrimSpace(string(content))
	}
	if value == "" {
		return fallback
	}
	if strings.HasPrefix(strings.ToLower(value), "change-me") {
		e.Fail(name, "still has the example value")
	}
	return value
}

// Required returns the setting and records a problem when it is not set.
func (e *Env) Required(name string) string {
	value := e.Optional(name, "")
	if value == "" {
		e.Fail(name, "is not set")
	}
	return value
}

// OneOf returns the setting, which must be one of these values. The first one is the default.
func (e *Env) OneOf(name string, values ...string) string {
	value := e.Optional(name, values[0])
	if !slices.Contains(values, value) {
		e.Fail(name, "must be one of: "+strings.Join(values, ", "))
	}
	return value
}

// Fail records a problem with a setting. Never put the value in the message: it may be a secret.
func (e *Env) Fail(name, problem string) {
	e.errs = append(e.errs, fmt.Errorf("%s %s", name, problem))
}

// Err returns all recorded problems, or nil.
func (e *Env) Err() error { return errors.Join(e.errs...) }
