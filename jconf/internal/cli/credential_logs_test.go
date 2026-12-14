package cli

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
)

func TestCredentialLogs(t *testing.T) {
	path := userConfig(t)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("VAULT_TOKEN", "vault-token-canary")
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	for _, status := range []int{200, 403} {
		http.DefaultTransport = referenceTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"data":{"data":{"token":"resolved-canary"}},"secret":"body-canary"}`)), Header: http.Header{}}, nil
		})
		writeConfigFile(t, path, fmt.Sprintf(referenceConfig, "{{vault:kv/private-canary#token}}")+"[vault]\naddress = 'https://vault.invalid'\n")
		for count := range 4 {
			var stderr bytes.Buffer
			root := newRoot(io.Discard)
			root.SetErr(&stderr)
			if err := root.PersistentFlags().Set("verbose", fmt.Sprint(count)); err != nil {
				t.Fatal(err)
			}
			_, err := pickTarget(root, config.Location{Path: path, Trusted: true})
			if (err == nil) != (status == 200) {
				t.Fatalf("status %d: unexpected error %v", status, err)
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
