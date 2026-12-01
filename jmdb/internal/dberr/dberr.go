// Package dberr classifies errors into exit codes and renders "error:<type>|<message>".
package dberr

import (
	"errors"
	"fmt"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// Exit codes; the canonical table is lib/errs, the meanings are in skills/jmdb/SKILL.md.
const (
	CodeOK       = int(errs.OK)
	CodeSQL      = int(errs.SQL)
	CodeConn     = int(errs.Upstream)
	CodeNoConn   = int(errs.Config)
	CodeNotFound = int(errs.NotFound)
	CodeUsage    = int(errs.Usage)
)

var codes = map[string]int{
	"sql_error":  CodeSQL,
	"conn_error": CodeConn,
	"no_conn":    CodeNoConn,
	"not_found":  CodeNotFound,
	"usage":      CodeUsage,
}

// Error carries the error type tag used for both rendering and the exit code.
type Error struct {
	Type string
	Msg  string
}

func (e *Error) Error() string {
	return "error:" + e.Type + "|" + e.Msg
}

func SQL(err error) error { return &Error{Type: "sql_error", Msg: err.Error()} }

func Conn(err error) error { return &Error{Type: "conn_error", Msg: err.Error()} }

func NoConn() error { return &Error{Type: "no_conn", Msg: "no active connection"} }

// Config reports a missing or unreadable connections file; it exits with the same
// code as NoConn, because the config is what is missing.
func Config(format string, args ...any) error {
	return &Error{Type: "no_conn", Msg: fmt.Sprintf(format, args...)}
}

func NotFound(msg string) error { return &Error{Type: "not_found", Msg: msg} }

func Usage(msg string) error { return &Error{Type: "usage", Msg: msg} }

// Render formats err for stderr; unclassified errors are classified first.
func Render(err error) string {
	if err == nil {
		return ""
	}
	var classified *Error
	if !errors.As(err, &classified) {
		classified = &Error{Type: classifyType(err), Msg: err.Error()}
	}
	return classified.Error()
}

// Code returns the process exit code for err.
func Code(err error) int {
	if err == nil {
		return CodeOK
	}
	var classified *Error
	if errors.As(err, &classified) {
		if code, ok := codes[classified.Type]; ok {
			return code
		}
	}
	return codes[classifyType(err)]
}

// Classify tags a driver error; already classified errors pass through.
func Classify(err error) error {
	if err == nil {
		return nil
	}
	var classified *Error
	if errors.As(err, &classified) {
		return err
	}
	return &Error{Type: classifyType(err), Msg: err.Error()}
}

func classifyType(err error) string {
	msg := strings.ToLower(err.Error())
	// "connection refused" is covered by "connect".
	for _, needle := range []string{"connect", "dial", "no such host", "authentication", "timeout"} {
		if strings.Contains(msg, needle) {
			return "conn_error"
		}
	}
	for _, needle := range []string{"no such table", "does not exist", "unknown table", "unknown database"} {
		if strings.Contains(msg, needle) {
			return "not_found"
		}
	}
	return "sql_error"
}
