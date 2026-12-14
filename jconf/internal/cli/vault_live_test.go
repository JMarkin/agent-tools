//go:build integration

package cli

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
)

func TestVaultLive(t *testing.T) {
	address := os.Getenv("JCONF_TEST_VAULT_ADDR")
	token := os.Getenv("JCONF_TEST_VAULT_TOKEN")
	if address == "" || token == "" {
		t.Skip("requires JCONF_TEST_VAULT_ADDR and JCONF_TEST_VAULT_TOKEN")
	}

	endpoint, err := url.Parse(address)
	if err != nil || endpoint.Host == "" || endpoint.User != nil ||
		endpoint.RawQuery != "" || endpoint.Fragment != "" ||
		(endpoint.Scheme != "https" && endpoint.Scheme != "http") {
		t.Fatal("JCONF_TEST_VAULT_ADDR must be an HTTP(S) URL without credentials, query or fragment")
	}

	// Hide keyring executables so only the explicit test credential can answer.
	t.Setenv("PATH", t.TempDir())
	t.Setenv("VAULT_TOKEN", token)

	body := fmt.Sprintf(`[vault]
address = %q
kv = 2
timeout = "5s"

[targets.vault_live]
url = "http://127.0.0.1"
token = "{{vault:secret/agent-tools#token}}"
`, address)
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal("could not write non-secret test config")
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal("could not load non-secret test config")
	}
	target, err := cfg.Pick("vault_live")
	if err != nil {
		t.Fatal("could not select live test target")
	}
	// Omit upstream diagnostics entirely: a live response may contain credentials.
	if err := target.ResolveToken("", true); err != nil {
		t.Fatal("Vault token resolution failed; check fixture, connectivity and read permission")
	}
	if target.Secret() == "" || target.Secret() == target.Token {
		t.Fatal("Vault reference did not resolve to a non-empty credential")
	}
}
