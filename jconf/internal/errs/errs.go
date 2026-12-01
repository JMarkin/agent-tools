// Package errs maps failures to the documented exit codes and one-line reports.
package errs

import liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"

// Code is a process exit code. Agents branch on it: append new codes, never renumber.
type Code = liberrs.Code

// Error is the shared typed error; jconf renders its hint inline.
type Error = liberrs.Error

// The documented exit codes.
const (
	OK       Code = 0
	Failure  Code = 1
	Usage    Code = 2
	Config   Code = 3
	NotFound Code = 4
	Upstream Code = 5
	Busy     Code = 6
	Auth     Code = 7
	Conflict Code = 8
)

// New builds an error with a formatted message.
func New(code Code, format string, args ...any) *Error {
	e := liberrs.New(code, format, args...)
	e.Inline = true
	return e
}

// Wrap gives a cause an exit code and a formatted message.
func Wrap(code Code, err error, format string, args ...any) *Error {
	e := liberrs.Wrap(code, err, format, args...)
	e.Inline = true
	return e
}

// CodeOf returns the exit code for err; an unclassified error is a plain failure.
func CodeOf(err error) Code { return liberrs.CodeOf(err) }

// Render formats err for stderr; a nil error renders as an empty string.
func Render(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
