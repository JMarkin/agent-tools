// Package secret re-exports the shared credential resolution under the names
// jmmail call sites already use.
package secret

import libsecret "git.jmarkin.ru/jmarkin/agent-tools/lib/secret"

// Lookup reads a secret from an external store; tests swap it for a fake.
type Lookup = libsecret.Lookup

// Keychain reads a generic password from the macOS keychain.
func Keychain(service, account string) (string, error) {
	return libsecret.Keychain(service, account)
}

// Resolve returns the first non-empty source: env var, keychain, config value.
func Resolve(envName, service, account, fromConfig string, keychain Lookup) string {
	return libsecret.Resolve(envName, service, account, fromConfig, keychain)
}
