package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestURLLoggingOfflineAccount(t *testing.T) {
	const target = "https://unregistered-user:unregistered-password@mail.invalid/private-path?access_token=unregistered-query#unregistered-fragment"
	path := filepath.Join(t.TempDir(), "config.toml")
	body := fmt.Sprintf("default_account = 'unit'\n[accounts.unit]\nprotocol = 'ews'\nemail = 'unit@example.test'\n[accounts.unit.ews]\nurl = %q\n", target)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var baseline string
	for count := range 4 {
		var stdout, stderr bytes.Buffer
		args := []string{"--config", path, "status"}
		if count > 0 {
			args = append(args, "-"+strings.Repeat("v", count))
		}
		code := ExecuteArgs(args, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("code=%d stderr=%s", code, stderr.String())
		}
		if count == 0 {
			baseline = stdout.String()
		} else if stdout.String() != baseline {
			t.Fatalf("verbose changed stdout: %q != %q", stdout.String(), baseline)
		}
		got := stderr.String()
		for _, secret := range []string{"unregistered-user", "unregistered-password", "unregistered-query", "unregistered-fragment", "private-path"} {
			if strings.Contains(got, secret) {
				t.Fatalf("private URL data in stderr: %s", got)
			}
		}
		if count == 0 && got != "" {
			t.Fatalf("default logs: %s", got)
		}
		if count > 0 && !strings.Contains(got, "info: account unit (ews https://mail.invalid)") {
			t.Fatalf("missing account origin: %s", got)
		}
	}
}
