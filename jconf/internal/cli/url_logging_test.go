package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestURLLoggingDryRun(t *testing.T) {
	const target = "https://unregistered-user:unregistered-password@wiki.invalid/private-path?access_token=unregistered-query#unregistered-fragment"
	path := filepath.Join(t.TempDir(), "config.toml")
	body := fmt.Sprintf("default = 'unit'\n[targets.unit]\nurl = %q\n", target)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var baseline string
	for count := range 4 {
		var stdout, stderr bytes.Buffer
		args := []string{"--config", path, "--token", "fixture-token", "page", "create", "--space", "DEV", "--title", "New", "--body", "hi", "--dry-run"}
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
		if count > 0 {
			for _, event := range []string{"info: target unit (https://wiki.invalid)", "info: confluence https://wiki.invalid", "info: dry-run: POST"} {
				if !strings.Contains(got, event) {
					t.Fatalf("missing %q: %s", event, got)
				}
			}
		}
	}
}
