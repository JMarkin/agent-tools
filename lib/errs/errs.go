// Package errs holds the typed error every tool maps to its own exit-code table.
package errs

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
)

// Code is a process exit code. Every tool emits from the one table below, so an
// agent branching on a number reads the same meaning whatever binary it called.
type Code int

// The canonical table. Append new codes, never renumber: agents parse these.
const (
	OK          Code = 0
	Failure     Code = 1
	Usage       Code = 2
	Config      Code = 3 // config missing, unreadable or invalid; nothing to connect to
	NotFound    Code = 4
	Auth        Code = 5
	Busy        Code = 6
	Conflict    Code = 7
	Network     Code = 8
	Blocked     Code = 9
	Unreadable  Code = 10
	CacheMiss   Code = 11
	SQL         Code = 12
	Upstream    Code = 13
	Unsupported Code = 14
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

// RedactionFloor is the shortest value Register masks. A shorter credential
// would mangle ordinary text, so the tool that owns one rejects it instead.
const RedactionFloor = 3

// secret is one resolved credential plus a replacement long enough not to leak
// a hint of its length.
type secret struct {
	value string
	mask  string
}

var (
	registryMu sync.RWMutex
	registry   []secret
)

// userinfoRE matches scheme://user[:password]@ so passwords in URLs never print.
var userinfoRE = regexp.MustCompile(`(://)[^/@\s]+@`)

// Register records a resolved secret so Scrub masks it in every later report.
func Register(value string) {
	if len(value) < RedactionFloor {
		return // too short to mask without mangling ordinary text
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	for _, known := range registry {
		if known.value == value {
			return
		}
	}
	registry = append(registry, secret{value: value, mask: strings.Repeat("*", 8)})
}

// ResetSecrets drops the registry; tests use it to stay independent.
func ResetSecrets() {
	registryMu.Lock()
	defer registryMu.Unlock()
	registry = nil
}

// Scrub masks registered secrets and URL credentials in one pass.
func Scrub(text string) string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	for _, known := range registry {
		text = strings.ReplaceAll(text, known.value, known.mask)
	}
	return userinfoRE.ReplaceAllString(text, "${1}***@")
}
