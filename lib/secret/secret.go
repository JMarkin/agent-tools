// Package secret resolves a credential from the sources every tool supports:
// an explicit value, the environment, the OS keychain, then the config file.
package secret

import (
	"net/url"
	"os"
	"os/exec"
	"strings"
)

// Lookup reads a secret from an external store; tests swap it for a fake.
type Lookup func(service, account string) (string, error)

// runSecurity is the exec seam: tests answer without touching the keychain.
var runSecurity = func(args ...string) ([]byte, error) {
	// #nosec G204 — arguments are account names from the user's own config.
	return exec.Command("security", args...).Output()
}

// Keychain reads a generic password from the macOS keychain.
func Keychain(service, account string) (string, error) {
	out, err := runSecurity("find-generic-password", "-s", service, "-a", account, "-w")
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

// Resolve returns the first non-empty source: env var, keychain, then the value
// from the config file. A caller that must not attach env or keychain secrets to
// a discovered config passes an empty envName and service.
func Resolve(envName, service, account, fromConfig string, keychain Lookup) string {
	if envName != "" {
		if value := os.Getenv(envName); value != "" {
			return value
		}
	}
	if keychain != nil && service != "" && account != "" {
		if value, err := keychain(service, account); err == nil && value != "" {
			return value
		}
	}
	return fromConfig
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
