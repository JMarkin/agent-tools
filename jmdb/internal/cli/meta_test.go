package cli_test

import (
	"strings"
	"testing"
)

// statusFields splits one status line into its pipe-separated fields.
func statusFields(t *testing.T, stdout string) []string {
	t.Helper()
	line, ok := strings.CutSuffix(stdout, "\n")
	if !ok {
		t.Fatalf("stdout = %q, want one newline-terminated line", stdout)
	}
	return strings.Split(line, "|")
}

// connectSeeded connects url as alias, creates the users table and fills two rows, so a
// read-only re-connect finds a file it may open.
func connectSeeded(t *testing.T, url, alias string) {
	t.Helper()
	steps := [][]string{
		{"connect", url, "--as", alias},
		{"exec", "CREATE TABLE users(id INTEGER PRIMARY KEY, name TEXT)"},
		{"exec", "INSERT INTO users VALUES (1, 'alice'), (2, 'bob')"},
	}
	for _, args := range steps {
		if _, stderr, code := run(t, args...); code != 0 {
			t.Fatalf("%v: code %d, stderr %q", args, code, stderr)
		}
	}
}

// TestStatusMarksReadOnlyAlias pins the additive 4th field: a reader splitting on "|"
// still gets alias, driver and URL in fields 1-3.
func TestStatusMarksReadOnlyAlias(t *testing.T) {
	setup(t)
	url := sqliteURL(t, "prod.db")
	connectSeeded(t, url, "prod")

	stdout, stderr, code := run(t, "connect", url, "--as", "prod", "--readonly")
	if code != 0 {
		t.Fatalf("connect --readonly: code %d, stderr %q", code, stderr)
	}
	if want := "connected:prod\n"; stdout != want {
		t.Errorf("connect stdout = %q, want %q (the flag adds no output)", stdout, want)
	}

	stdout, stderr, code = run(t, "status")
	if code != 0 {
		t.Fatalf("status: code %d, stderr %q", code, stderr)
	}
	if want := "prod|sqlite|" + url + "|readonly\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if fields := statusFields(t, stdout); len(fields) != 4 {
		t.Errorf("fields = %v, want 4", fields)
	}
}

// TestStatusUnmarkedForWritableAlias keeps a writable connection's line byte-identical
// to the pre-feature three fields.
func TestStatusUnmarkedForWritableAlias(t *testing.T) {
	setup(t)
	url := sqliteURL(t, "dev.db")
	if _, stderr, code := run(t, "connect", url, "--as", "dev"); code != 0 {
		t.Fatalf("connect: code %d, stderr %q", code, stderr)
	}

	stdout, stderr, code := run(t, "status")
	if code != 0 {
		t.Fatalf("status: code %d, stderr %q", code, stderr)
	}
	if want := "dev|sqlite|" + url + "\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if fields := statusFields(t, stdout); len(fields) != 3 {
		t.Errorf("fields = %v, want 3", fields)
	}
	if strings.Contains(stdout, "readonly") {
		t.Errorf("stdout = %q, want no readonly field", stdout)
	}
}

// TestStatusNeverMarksEnvConnection: JMDB_URL resolves to a connection with no config
// entry, so there is no stored protection to report (FR-011).
func TestStatusNeverMarksEnvConnection(t *testing.T) {
	setup(t)
	connectSeeded(t, sqliteURL(t, "prod.db"), "prod")
	if _, stderr, code := run(t, "connect", sqliteURL(t, "prod.db"), "--as", "prod", "--readonly"); code != 0 {
		t.Fatalf("connect --readonly: code %d, stderr %q", code, stderr)
	}
	envURL := sqliteURL(t, "env.db")
	t.Setenv("JMDB_URL", envURL)

	stdout, stderr, code := run(t, "status")
	if code != 0 {
		t.Fatalf("status: code %d, stderr %q", code, stderr)
	}
	if want := "env|sqlite|" + envURL + "\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if fields := statusFields(t, stdout); len(fields) != 3 {
		t.Errorf("fields = %v, want 3", fields)
	}
}
