package cli

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
)

func TestCredentialLogs(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("JMDB_URL", "")
	t.Setenv("VAULT_TOKEN", "vault-token-canary")
	path := filepath.Join(t.TempDir(), "config.toml")
	store.SetPath(path)
	t.Cleanup(func() { store.SetPath("") })
	for _, status := range []int{200, 403} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			fmt.Fprint(w, `{"data":{"data":{"url":"postgres://reader:resolved-canary@db.invalid/app"}},"secret":"body-canary"}`)
		}))
		t.Cleanup(server.Close)
		body := "active = 'work'\n[connections.work]\nurl = '{{vault:kv/private-canary#url}}'\n[vault]\naddress = '" + server.URL + "'\n"
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		for count := range 4 {
			var stderr bytes.Buffer
			root := newRoot(strings.NewReader(""), io.Discard)
			root.SetErr(&stderr)
			if err := root.PersistentFlags().Set("verbose", fmt.Sprint(count)); err != nil {
				t.Fatal(err)
			}
			_, _, err := active(root)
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
			if count > 1 && !strings.Contains(got, "credential policy: trusted=true") {
				t.Fatalf("missing trust decision: %s", got)
			}
			for _, canary := range []string{"vault-token-canary", "resolved-canary", "private-canary", "body-canary", "{{vault:"} {
				if strings.Contains(got, canary) {
					t.Fatalf("credential data leaked in logs: %s", got)
				}
			}
		}
	}
}
