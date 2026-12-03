// Package errs maps failures to the documented exit codes and one-line reports.
package errs

import liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"

// Code is a process exit code. Agents branch on it: append new codes, never renumber.
type Code = liberrs.Code

// Error is the shared typed error; jconf renders its hint inline.
type Error = liberrs.Error

// The documented exit codes; the numbers live in lib/errs.
const (
	OK       Code = liberrs.OK
	Failure  Code = liberrs.Failure
	Usage    Code = liberrs.Usage
	Config   Code = liberrs.Config
	NotFound Code = liberrs.NotFound
	Upstream Code = liberrs.Upstream
	Busy     Code = liberrs.Busy
	Auth     Code = liberrs.Auth
	Conflict Code = liberrs.Conflict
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

// Scrub masks registered secrets and URL credentials in one pass.
func Scrub(text string) string { return liberrs.Scrub(text) }

// ResetSecrets drops the registry; one run never scrubs with another's secret.
func ResetSecrets() { liberrs.ResetSecrets() }

// Register records a secret so every later diagnostic masks it.
func Register(value string) { liberrs.Register(value) }

// Render formats err for stderr; a nil error renders as an empty string.
func Render(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
