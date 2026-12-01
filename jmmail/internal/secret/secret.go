// Package secret resolves an account password: environment, keychain, then config.
package secret

import (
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

// Resolve returns the first non-empty source: env var, keychain, config value.
func Resolve(envName, service, account, fromConfig string, keychain Lookup) string {
	if value := os.Getenv(envName); value != "" {
		return value
	}
	if keychain != nil && service != "" && account != "" {
		if value, err := keychain(service, account); err == nil && value != "" {
			return value
		}
	}
	return fromConfig
}
