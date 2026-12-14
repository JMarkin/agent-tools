// Package errs maps failures to the documented exit codes and one-line reports.
package errs

import (
	liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// Error is the shared typed error; jmmail only ever sets the code and message.
type Error = liberrs.Error

// Exit codes are the CLI contract: agents branch on them, so they only move with a spec change.
// The numbers live in lib/errs; int keeps them comparable with Code and ExecuteArgs.
const (
	CodeOK          = int(liberrs.OK)
	CodeFail        = int(liberrs.Failure)
	CodeConfig      = int(liberrs.Config)
	CodeAuth        = int(liberrs.Auth)
	CodeUnreachable = int(liberrs.Upstream)
	CodeNotFound    = int(liberrs.NotFound)
	CodeUnsupported = int(liberrs.Unsupported)
	CodeBusy        = int(liberrs.Busy)
)

func newf(code int, format string, args ...any) error {
	return liberrs.New(liberrs.Code(code), format, args...)
}

// Config reports a missing or invalid configuration.
func Config(format string, args ...any) error { return newf(CodeConfig, format, args...) }

// Auth reports rejected credentials.
func Auth(format string, args ...any) error { return newf(CodeAuth, format, args...) }

// Unreachable reports a server that cannot be contacted.
func Unreachable(format string, args ...any) error { return newf(CodeUnreachable, format, args...) }

// NotFound reports a message, attachment or folder jmmail cannot resolve.
func NotFound(format string, args ...any) error { return newf(CodeNotFound, format, args...) }

// Wrap gives a cause an exit code; errors.As still reaches the wrapped error.
func Wrap(code int, err error, format string, args ...any) error {
	return liberrs.Wrap(liberrs.Code(code), err, format, args...)
}

// Unsupported reports a command the active backend cannot serve.
func Unsupported(format string, args ...any) error {
	return newf(CodeUnsupported, format, args...)
}

// Busy reports a cache write lock held past cache_busy_timeout.
func Busy(format string, args ...any) error { return newf(CodeBusy, format, args...) }

// Code returns the exit code for err; an unclassified error is a plain failure.
func Code(err error) int {
	return int(liberrs.CodeOf(err))
}

// Register records a resolved secret so Scrub masks it in every later report.
func Register(value string) { liberrs.Register(value) }

// ResetSecrets drops the registry; tests use it to stay independent.
func ResetSecrets() { liberrs.ResetSecrets() }

// Scrub masks registered secrets and URL credentials in one pass.
func Scrub(text string) string { return liberrs.Scrub(text) }
