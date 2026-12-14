package cli

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

func TestCredentialLogs(t *testing.T) {
	t.Setenv("VAULT_TOKEN", "vault-token-canary")
	previousLookup, previousTransport := keychainLookup, http.DefaultTransport
	keychainLookup = func(_, _ string) (string, error) { return "", nil }
	t.Cleanup(func() { keychainLookup, http.DefaultTransport = previousLookup, previousTransport })
	acc := imapAccount()
	acc.Password = "{{vault:kv/private-canary#password}}"
	acc.Protocol = "unsupported"
	vault := config.VaultConfig{Address: "https://vault.invalid"}
	for _, status := range []int{200, 403} {
		http.DefaultTransport = referenceTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"data":{"data":{"password":"resolved-canary"}},"secret":"body-canary"}`)), Header: http.Header{}}, nil
		})
		for count := range 4 {
			var stderr bytes.Buffer
			_, err := connectAccount(acc, vault, true, liblog.FromCount(&stderr, "jmmail", count))
			if err == nil {
				t.Fatal("expected resolution or unsupported protocol error")
			}
			got := stderr.String()
			if count == 0 && got != "" {
				t.Fatalf("default logs = %q", got)
			}
			outcome := "succeeded"
			if status != 200 {
				outcome = "failed"
			}
			if count > 0 && !strings.Contains(got, "credential resolution "+outcome) {
				t.Fatalf("missing outcome at verbosity %d: %s", count, got)
			}
			if count > 1 && !strings.Contains(got, "credential reference source=vault") {
				t.Fatalf("missing source: %s", got)
			}
			for _, canary := range []string{"vault-token-canary", "resolved-canary", "private-canary", "body-canary", "{{vault:"} {
				if strings.Contains(got, canary) {
					t.Fatalf("credential data leaked in logs: %s", got)
				}
			}
		}
	}
}
