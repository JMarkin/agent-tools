package ref

import (
	"errors"
	"os"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

// resolve answers one reference. An explicit reference never falls through to
// another source: the config named one, so a miss is reported, not worked
// around.
func (o Options) resolve(r reference) (string, error) {
	if !o.Trusted {
		// A config that arrived with a clone gets nothing from outside itself, which
		// is the rule the tools already apply to an implicit source.
		return "", refused(r.source, r.arg)
	}
	switch r.source {
	case SourceEnv:
		return fromEnv(r.arg)
	case SourceKeyring:
		return fromKeyring(o.Keyring, r.arg)
	case SourceVault:
		return readVault(o, r)
	}
	return "", errs.New(errs.Config, "unknown source %q", r.source)
}

// fromEnv reads one variable. An unset and an empty variable are the same miss:
// an empty credential is never useful.
func fromEnv(name string) (string, error) {
	if value := os.Getenv(name); value != "" {
		return value, nil
	}
	return "", errs.New(errs.Config, "the env source holds no $%s", name)
}

// fromKeyring reads one entry through the injected chain, which may be nil when
// a tool has no keyring to offer. The lock stays wrapped so a caller can still
// name the manual unlock.
func fromKeyring(lookup secret.Lookup, arg string) (string, error) {
	if lookup == nil {
		return "", errs.New(errs.Config, "no keyring is configured for %s", arg)
	}
	service, account, _ := strings.Cut(arg, "/")
	value, err := lookup(service, account)
	if errors.Is(err, secret.ErrLocked) {
		return "", errs.Wrap(errs.Config, secret.ErrLocked,
			"the keyring holding %s is locked", arg).
			WithHint("unlock the keyring in your own terminal first: rbw unlock")
	}
	if err != nil {
		return "", errs.New(errs.Config, "the keyring did not answer for %s", arg)
	}
	if value == "" {
		return "", errs.New(errs.Config, "the keyring holds no %s", arg)
	}
	return value, nil
}

// refused names the source a trusted config refused. Untrusted config gets no
// environment, keychain or vault secret, and says so instead of failing quietly.
func refused(source, arg string) error {
	return errs.New(errs.Config, "a config found in the working directory gets no %s secret, and %s names one",
		source, arg)
}
