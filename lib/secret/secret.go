// Package secret resolves a credential from the sources every tool supports:
// the keyring, the environment, then the config file.
package secret

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
)

// Lookup reads a secret from an external store; tests swap it for a fake.
type Lookup func(service, account string) (string, error)

// Chain is the production keyring lookup: rbw, then the macOS keychain.
var Chain Lookup = chainLookup

// chainLookup tries rbw first, then the macOS keychain. A miss, a lock or any
// backend error advances instead of aborting.
func chainLookup(service, account string) (string, error) {
	rbwValue, rbwErr := RBW(service, account)
	if rbwErr == nil && rbwValue != "" {
		return rbwValue, nil
	}
	keychainValue, keychainErr := Keychain(service, account)
	if keychainErr == nil && keychainValue != "" {
		return keychainValue, nil
	}
	// Nothing answered: report the lock, so the caller can name the manual unlock.
	if errors.Is(rbwErr, ErrLocked) {
		return "", rbwErr
	}
	if rbwErr != nil {
		return "", rbwErr
	}
	return "", keychainErr
}

// Keychain reads a generic password from the macOS keychain.
func Keychain(service, account string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), keyringTimeout)
	defer cancel()

	out, _, err := runKeyring(ctx, "security", "find-generic-password", "-s", service, "-a", account, "-w")
	if err != nil {
		return "", err
	}
	value := strings.TrimRight(string(out), "\r\n")
	if value == "" {
		return "", errUnavailable
	}
	return value, nil
}

// Resolve returns the first non-empty source: the keyring, the environment, then
// the value from the config file. The error is the keyring's own failure --
// ErrLocked when a vault is locked -- so the caller can name the manual unlock
// when nothing answered. A caller that must not attach env or keyring secrets to
// a discovered config passes an empty envName and service.
func Resolve(envName, service, account, fromConfig string, keyring Lookup) (string, error) {
	var keyringErr error
	if keyring != nil && service != "" && account != "" {
		value, err := keyring(service, account)
		keyringErr = err
		if value != "" {
			return value, nil
		}
	}
	if envName != "" {
		if value := os.Getenv(envName); value != "" {
			return value, nil
		}
	}
	return fromConfig, keyringErr
}

// WithPassword puts password into a URL that carries none, so a secret can stay
// out of the config file. A URL that already names credentials wins: it is the
// explicit source.
func WithPassword(rawURL, user, password string) string {
	if password == "" || user == "" {
		return rawURL
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.User != nil {
		return rawURL
	}
	parsed.User = url.UserPassword(user, password)
	return parsed.String()
}
