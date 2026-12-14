package cli

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
)

func TestCredentialLogs(t *testing.T) {
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	options := ref.Options{Trusted: true, Vaults: map[string]ref.Backend{"": {Address: "https://vault.invalid"}},
		Token: func() (string, error) { return "vault-token-canary", nil }}
	for _, status := range []int{200, 403} {
		http.DefaultTransport = referenceTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"data":{"data":{"token":"resolved-canary"}},"secret":"body-canary"}`)), Header: http.Header{}}, nil
		})
		for count := range 4 {
			var stderr bytes.Buffer
			a := &app{log: liblog.FromCount(&stderr, "jget", count)}
			_, err := a.expandCodeHost(fetch.Entry{Token: "{{vault:kv/private-canary#token}}"}, options)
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
