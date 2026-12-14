// Package ref resolves a config value that names where it comes from:
// {{env:NAME}}, {{keyring:SERVICE/ACCOUNT}} or {{vault:MOUNT/PATH#FIELD}}.
// A value with no reference is returned untouched, so a tool that configures
// no reference makes no call of any kind.
package ref

import (
	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

// Options is everything one expansion needs. Trusted=false refuses keyring and
// vault references before any lookup, the way an untrusted config file already
// loses its environment and keychain sources.
type Options struct {
	Trusted bool
	// Keyring is the keyring chain; tests swap it, as every other caller does.
	Keyring secret.Lookup
	// Vaults maps a backend name to its configuration. Never holds a secret.
	Vaults map[string]Backend
	// Token resolves the vault token through the caller's own credential chain.
	Token func() (string, error)
}

// Expand resolves value when it is a reference and returns it otherwise. The
// result is never rescanned, so a reference resolves exactly once.
func Expand(key, value string, o Options) (string, error) {
	_, value, err := o.expand(key, value)
	return value, err
}

// ExpandResolved resolves a reference and names where the answer came from, so
// a report can say which source answered without a second lookup.
func (o Options) ExpandResolved(key, value string) (source, resolved string, err error) {
	source, value, err = o.expand(key, value)
	return source, value, err
}

// expand resolves one value and reports the source it read, which is empty for a
// literal. A malformed reference fails before any I/O.
func (o Options) expand(key, value string) (source, resolved string, err error) {
	parsed, err := parse(value, key)
	if err != nil {
		return "", "", errs.New(errs.Config, "%s: invalid source reference", key)
	}
	if !parsed.isRef {
		return "", parsed.literal, nil
	}
	resolved, err = o.resolve(parsed.ref)
	if err != nil {
		return "", "", err
	}
	errs.Register(resolved)
	return parsed.ref.source, resolved, nil
}
