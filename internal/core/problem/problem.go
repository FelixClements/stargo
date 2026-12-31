// Package problem is for a "no" that a person reads. A handler returns it as an error:
//
//	return nil, problem.New(http.StatusConflict, "already_sent", "This invoice was already sent.")
package problem

import (
	"net/http"
	"time"
)

// Error tells in plain words what is wrong, and what to do next.
type Error struct {
	Status int
	Code   string // for programs: it never changes
	Title  string
	Wait   time.Duration // after this time it may work, if that helps
}

func New(status int, code, title string) Error {
	return Error{Status: status, Code: code, Title: title, Wait: 0}
}

// Invalid is for a value that the contract cannot check.
func Invalid(title string) Error { return New(http.StatusBadRequest, "invalid_request", title) }

func (e Error) Error() string { return e.Title }
