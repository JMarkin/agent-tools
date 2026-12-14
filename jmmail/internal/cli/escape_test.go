package cli

import (
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
)

func TestAccountPasswordKeepsEscapedLiteral(t *testing.T) {
	previous := keychainLookup
	keychainLookup = func(_, _ string) (string, error) { return "", nil }
	t.Cleanup(func() { keychainLookup = previous })
	acc := imapAccount()
	acc.Password = "{{{env:NOT_A_LOOKUP}}"
	t.Setenv(acc.EnvPasswordName(), "")
	for _, trusted := range []bool{false, true} {
		got, _, err := accountPassword(acc, config.VaultConfig{}, trusted)
		if err != nil || got != "{{env:NOT_A_LOOKUP}}" {
			t.Fatalf("trusted %t: password = %q, err = %v", trusted, got, err)
		}
	}
}
