package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
)

func TestURLLoggingConnectFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { store.SetPath("") })
	const target = "clickhouse://unregistered-user:unregistered-password@db.invalid:8123/private-path?password=unregistered-query#unregistered-fragment"
	path := filepath.Join(t.TempDir(), "config.toml")
	for count := range 4 {
		var stdout, stderr bytes.Buffer
		args := []string{"--config", path, "connect", target, "--as", "unit"}
		if count > 0 {
			args = append(args, "-"+strings.Repeat("v", count))
		}
		code := ExecuteArgs(args, strings.NewReader(""), &stdout, &stderr)
		if code != dberr.CodeConn || stdout.Len() != 0 {
			t.Fatalf("code=%d stdout=%q stderr=%s", code, stdout.String(), stderr.String())
		}
		got := stderr.String()
		for _, secret := range []string{"unregistered-user", "unregistered-password", "unregistered-query", "unregistered-fragment", "private-path"} {
			if strings.Contains(got, secret) {
				t.Fatalf("private URL data in stderr: %s", got)
			}
		}
		if count > 0 && !strings.Contains(got, "info: connect clickhouse clickhouse://db.invalid:8123 read-only=false") {
			t.Fatalf("missing connect origin: %s", got)
		}
		if count > 1 && !strings.Contains(got, "debug: connect clickhouse failed in") {
			t.Fatalf("missing failure event: %s", got)
		}
	}
}

func TestURLLoggingSavedLocalConnection(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(func() { store.SetPath("") })
	target := "sqlite://" + filepath.Join(dir, "unregistered-local-path.db") + "?password=unregistered-query#unregistered-fragment"
	var stdout, stderr bytes.Buffer
	code := ExecuteArgs([]string{"--config", filepath.Join(dir, "config.toml"), "-vvv", "connect", target, "--as", "unit"}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 || stdout.String() != "connected:unit\n" {
		t.Fatalf("code=%d stdout=%q stderr=%s", code, stdout.String(), stderr.String())
	}
	got := stderr.String()
	for _, secret := range []string{"unregistered-local-path", "unregistered-query", "unregistered-fragment"} {
		if strings.Contains(got, secret) {
			t.Fatalf("private DSN data in stderr: %s", got)
		}
	}
	for _, event := range []string{"info: connect sqlite [redacted target]", "debug: saved connection unit ([redacted target])"} {
		if !strings.Contains(got, event) {
			t.Fatalf("missing %q: %s", event, got)
		}
	}
}
