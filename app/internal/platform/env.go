// Package platform holds technical code that every feature may use.
package platform

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// Env reads settings from environment variables. It collects every problem, so
// that one start shows all missing settings at once. For secrets in files, set
// NAME_FILE to a path instead of setting NAME.
type Env struct {
	lookup func(string) string
	errs   []error
}

func NewEnv() *Env { return &Env{lookup: os.Getenv} }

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

// Fail records a problem with a setting. Never put the value in the message: it may be a secret.
func (e *Env) Fail(name, problem string) {
	e.errs = append(e.errs, fmt.Errorf("%s %s", name, problem))
}

// Err returns all recorded problems, or nil.
func (e *Env) Err() error { return errors.Join(e.errs...) }
