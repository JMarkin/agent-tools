package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
)

const statusFixture = `
default_account = "work"

[accounts.work]
protocol = "imap"
email = "user@example.com"

[accounts.work.imap]
host = "imap.example.com"
`

func TestStatusPrintsAccountWithoutNetwork(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(statusFixture), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Setenv("JMMMAIL_CONFIG", path)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	var stdout, stderr bytes.Buffer
	code := ExecuteArgs([]string{"status"}, &stdout, &stderr)
	if code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{"account: work", "protocol: imap", "imap.example.com:993", "jmmail/work.db"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

// writePasswordConfig writes a config carrying a plaintext password at mode.
func writePasswordConfig(t *testing.T, mode os.FileMode) (path, secret string) {
	t.Helper()
	const password = "pa55word-example"
	body := `
default_account = "work"

[accounts.work]
protocol = "imap"
email = "user@example.com"
password = "` + password + `"

[accounts.work.imap]
host = "imap.example.com"
`
	path = filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	return path, password
}

func TestStatusWarnsOnGroupReadablePasswordConfig(t *testing.T) {
	path, secret := writePasswordConfig(t, 0o644)
	t.Setenv("JMMMAIL_CONFIG", path)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	var stdout, stderr bytes.Buffer
	code := ExecuteArgs([]string{"status"}, &stdout, &stderr)
	if code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, stderr.String())
	}
	warned := stderr.String()
	if !strings.Contains(warned, "note: "+path+" is group/world-readable") {
		t.Errorf("missing warning in stderr: %q", warned)
	}
	if strings.Contains(warned, secret) || strings.Contains(stdout.String(), secret) {
		t.Errorf("password leaked: stderr = %q, stdout = %q", warned, stdout.String())
	}
	if strings.Count(warned, "group/world-readable") != 1 {
		t.Errorf("want exactly one warning, stderr = %q", warned)
	}
	if strings.Contains(stdout.String(), "note:") {
		t.Errorf("notes belong on stderr, stdout = %q", stdout.String())
	}
}

func TestStatusSilentOnPrivatePasswordConfig(t *testing.T) {
	path, _ := writePasswordConfig(t, 0o600)
	t.Setenv("JMMMAIL_CONFIG", path)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	var stdout, stderr bytes.Buffer
	if code := ExecuteArgs([]string{"status"}, &stdout, &stderr); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, stderr.String())
	}
	if strings.Contains(stderr.String(), "group/world-readable") {
		t.Errorf("unexpected warning: %q", stderr.String())
	}
}

func TestStatusFailsWithoutConfig(t *testing.T) {
	t.Setenv("JMMMAIL_CONFIG", filepath.Join(t.TempDir(), "absent.toml"))

	var stdout, stderr bytes.Buffer
	code := ExecuteArgs([]string{"status"}, &stdout, &stderr)
	if code != errs.CodeConfig {
		t.Fatalf("code = %d, want %d", code, errs.CodeConfig)
	}
	if !strings.HasPrefix(stderr.String(), "jmmail: ") {
		t.Errorf("stderr = %q", stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout must stay empty, got %q", stdout.String())
	}
}

func TestUnknownCommandIsAConfigError(t *testing.T) {
	t.Setenv("JMMMAIL_CONFIG", filepath.Join(t.TempDir(), "absent.toml"))

	var stdout, stderr bytes.Buffer
	code := ExecuteArgs([]string{"nonsense"}, &stdout, &stderr)
	if code == errs.CodeOK {
		t.Fatalf("unknown command must fail, stdout = %q", stdout.String())
	}
}

func TestBusyMapsToExitSeven(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	body := `
default_account = "work"

[accounts.work]
protocol = "imap"
email = "user@example.com"
cache_busy_timeout = "100ms"

[accounts.work.imap]
host = "imap.example.com"
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Setenv("JMMMAIL_CONFIG", path)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("JMMMAIL_WORK_PASSWORD", "example-password")
	useBackend(t, &stubBackend{})

	holder, err := cache.OpenWriter(t.Context(), cache.DefaultPath("work"), time.Second)
	if err != nil {
		t.Fatalf("prepare cache: %v", err)
	}
	t.Cleanup(func() { _ = holder.Close() })

	var stdout, stderr bytes.Buffer
	if code := ExecuteArgs([]string{"sync"}, &stdout, &stderr); code != errs.CodeBusy {
		t.Fatalf("code = %d, want %d (stderr %s)", code, errs.CodeBusy, stderr.String())
	}
	if !strings.Contains(stderr.String(), "cache busy") {
		t.Fatalf("stderr = %q", stderr.String())
	}
	if lines := strings.Split(strings.TrimRight(stderr.String(), "\n"), "\n"); len(lines) != 1 {
		t.Fatalf("want one line, stderr = %q", stderr.String())
	}
}
