package ref

import (
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// Source names a place a value can come from, spelled inside a reference.
const (
	SourceEnv     = "env"
	SourceKeyring = "keyring"
	SourceVault   = "vault"
)

// Delimiters of a reference, and the form that escapes the opening one.
const (
	open   = "{{"
	closeB = "}}"
	escape = "{{{"
)

// reference is one parsed reference. Backend is empty for every source but
// vault, where it names the [vault.backends.<name>] table.
type reference struct {
	source  string
	backend string
	arg     string // an env name, SERVICE/ACCOUNT, or MOUNT/PATH
	field   string // the vault record field after '#'
}

// parsed is what one config value turns into: either a literal, possibly
// de-escaped, or a reference to resolve.
type parsed struct {
	isRef   bool
	literal string
	ref     reference
}

// parse reads value as a whole value. Text that merely contains a reference is
// an error rather than a partial match; that failure arrives before any I/O.
func parse(value, key string) (parsed, error) {
	if !strings.Contains(value, open) {
		return parsed{literal: value}, nil
	}
	if strings.HasPrefix(value, escape) {
		return parsed{literal: deescape(value)}, nil
	}
	if len(value) < len(open)+len(closeB) || !strings.HasPrefix(value, open) || !strings.HasSuffix(value, closeB) {
		return parsed{}, errs.New(errs.Config, "%s: %s must be a whole-value reference, not text around one", key, value)
	}
	inner := strings.TrimSpace(value[len(open) : len(value)-len(closeB)])
	if strings.Contains(inner, open) || strings.Contains(inner, closeB) {
		return parsed{}, errs.New(errs.Config, "%s: %s must be exactly one reference", key, value)
	}
	name, arg, found := strings.Cut(inner, ":")
	if !found {
		return parsed{}, errs.New(errs.Config, "%s: %s names no source", key, value)
	}
	ref, err := buildRef(key, value, strings.TrimSpace(name), strings.TrimSpace(arg))
	if err != nil {
		return parsed{}, err
	}
	return parsed{isRef: true, ref: ref}, nil
}

// buildRef checks one source's argument shape. An unknown source name is an
// error here, never a literal, so a typo costs no network call.
func buildRef(key, value, name, arg string) (reference, error) {
	source, backend, named := strings.Cut(name, ".")
	if named && (source != SourceVault || strings.TrimSpace(backend) == "") {
		return reference{}, errs.New(errs.Config, "%s: %s has an invalid backend", key, value)
	}
	if arg == "" {
		return reference{}, errs.New(errs.Config, "%s: %s has an empty argument", key, value)
	}
	switch source {
	case SourceEnv:
		return reference{source: SourceEnv, arg: arg}, nil
	case SourceKeyring:
		return buildKeyring(key, value, arg)
	case SourceVault:
		return buildVault(key, value, arg, strings.TrimSpace(backend))
	}
	return reference{}, errs.New(errs.Config, "%s: %s names the unknown source %q", key, value, name)
}

// buildKeyring splits SERVICE/ACCOUNT. The account may itself hold a slash, so
// the split happens at the first one only.
func buildKeyring(key, value, arg string) (reference, error) {
	service, account, found := strings.Cut(arg, "/")
	if !found || service == "" || account == "" {
		return reference{}, errs.New(errs.Config, "%s: %s must be SERVICE/ACCOUNT", key, value)
	}
	return reference{source: SourceKeyring, arg: arg}, nil
}

// buildVault splits MOUNT/PATH from the required record field. The engine
// version never appears here: it is a backend setting.
func buildVault(key, value, arg, backend string) (reference, error) {
	target, field, found := strings.Cut(arg, "#")
	if !found || strings.TrimSpace(target) == "" || strings.TrimSpace(field) == "" {
		return reference{}, errs.New(errs.Config, "%s: %s must be MOUNT/PATH#FIELD", key, value)
	}
	mount, secretPath, found := strings.Cut(strings.TrimSpace(target), "/")
	if !found || mount == "" || secretPath == "" {
		return reference{}, errs.New(errs.Config, "%s: %s must be MOUNT/PATH#FIELD", key, value)
	}
	return reference{source: SourceVault, backend: backend, arg: strings.TrimSpace(target), field: field}, nil
}

// deescape drops the third brace, so {{{vault:x}} reads as the literal it is.
func deescape(value string) string {
	return value[1:]
}

// SourceOf names the source a reference reads, without reading anything: a
// report answers "where does this come from" while a vault is down.
func SourceOf(value string) (string, error) {
	parsed, err := parse(value, "reference")
	if err != nil {
		return "", errs.New(errs.Config, "invalid source reference")
	}
	if !parsed.isRef {
		return "", errs.New(errs.Config, "value is not a source reference")
	}
	return parsed.ref.source, nil
}

// Reference validates syntax without I/O and preserves the original reference text.
func Reference(value string) (string, bool) {
	parsed, err := parse(value, "reference")
	if err != nil || !parsed.isRef {
		return "", false
	}
	return value, true
}
