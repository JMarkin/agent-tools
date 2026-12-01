// Package errs maps failures to the documented exit codes and one-line reports.
package errs

import (
	"regexp"
	"strings"
	"sync"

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
	if len(value) < 3 {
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
