// Package errs holds the typed error every tool maps to its own exit-code table.
package errs

import (
	"errors"
	"fmt"
)

// Code is a process exit code. Each tool owns its numbered table.
type Code int

// OK and Failure are shared by every table: anything unclassified is a plain failure.
const (
	OK      Code = 0
	Failure Code = 1
)

// Error carries an exit code, an agent-facing message and an optional hint.
type Error struct {
	Code Code
	Msg  string
	Hint string
	Err  error
	// Inline renders the hint in parentheses on the message line instead of
	// a separate indented line; jconf reports one line per failure.
	Inline bool
}

// Error implements error. The cause is appended, then any hint, indented on
// its own line unless Inline is set.
func (e *Error) Error() string {
	msg := e.Msg
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	if e.Hint == "" {
		return msg
	}
	if e.Inline {
		return msg + " (hint: " + e.Hint + ")"
	}
	return msg + "\n  hint: " + e.Hint
}

// Unwrap exposes the wrapped cause.
func (e *Error) Unwrap() error { return e.Err }

// New builds an error with a formatted message.
func New(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, args...)}
}

// Wrap gives a cause an exit code and a formatted message.
func Wrap(code Code, err error, format string, args ...any) *Error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, args...), Err: err}
}

// WithHint attaches an actionable hint and returns the same error.
func (e *Error) WithHint(format string, args ...any) *Error {
	e.Hint = fmt.Sprintf(format, args...)
	return e
}

// CodeOf reports the exit code for any error.
func CodeOf(err error) Code {
	if err == nil {
		return OK
	}
	var target *Error
	if errors.As(err, &target) {
		return target.Code
	}
	return Failure
}
