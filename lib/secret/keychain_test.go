package secret

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeSecurity puts a stub `security` first on PATH and returns the file that
// records the arguments: the shared resolver reaches the binary through PATH.
func fakeSecurity(t *testing.T, password string) string {
	t.Helper()
	dir := t.TempDir()
	record := filepath.Join(dir, "calls")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + record + "\n"
	if password == "" {
		script += "echo 'security: item not found' >&2\nexit 44\n"
	} else {
		script += "printf '%s\\n' '" + password + "'\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "security"), []byte(script), 0o700); err != nil {
		t.Fatalf("write stub: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return record
}

func TestKeychainTrimsTheTrailingNewline(t *testing.T) {
	fakeSecurity(t, "pa55word")
	got, err := Keychain("jmmail", "user@example.com")
	if err != nil {
		t.Fatalf("keychain: %v", err)
	}
	if got != "pa55word" {
		t.Fatalf("password = %q", got)
	}
}

func TestKeychainQueriesServiceAndAccount(t *testing.T) {
	record := fakeSecurity(t, "pa55word")

	if _, err := Keychain("jmmail", "user@example.com"); err != nil {
		t.Fatalf("keychain: %v", err)
	}
	raw, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("read calls: %v", err)
	}
	called := string(raw)
	for _, want := range []string{"find-generic-password", "-s jmmail", "-a user@example.com", "-w"} {
		if !strings.Contains(called, want) {
			t.Errorf("lookup misses %q: %s", want, called)
		}
	}
}

func TestKeychainReportsAMissingItem(t *testing.T) {
	fakeSecurity(t, "")
	if _, err := Keychain("jmmail", "user@example.com"); err == nil {
		t.Fatal("a missing item must fail")
	}
}
