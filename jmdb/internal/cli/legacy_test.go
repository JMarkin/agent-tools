package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// legacyBody is a previous-format store; the refusal must never parse or quote it.
const legacyBody = `{"connections":{"prod":{"url":"sqlite:///tmp/app.db","driver":"sqlite"}},"active":"prod"}`

// seedLegacy writes the old-format store into the project directory, where jmdb searches
// first, and returns its path.
func seedLegacy(t *testing.T) string {
	t.Helper()
	path := filepath.Join(".jmdb", "connections.json")
	if err := os.WriteFile(path, []byte(legacyBody), 0o600); err != nil {
		t.Fatalf("write old store: %v", err)
	}
	return path
}

// TestLegacyStoreRefusalEnvelope: one no_conn line on stderr, exit 3, empty stdout, the old
// file untouched and nothing created beside it.
func TestLegacyStoreRefusalEnvelope(t *testing.T) {
	setup(t)
	path := seedLegacy(t)

	stdout, stderr, code := run(t, "status")
	if code != 3 {
		t.Errorf("exit code = %d, want 3 (errs.Config)", code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	lines := strings.Split(strings.TrimSuffix(stderr, "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("stderr = %q, want exactly one line", stderr)
	}
	want := "error:no_conn|previous-format store .jmdb/connections.json; "
	if !strings.HasPrefix(lines[0], want) {
		t.Errorf("stderr = %q, want prefix %q", lines[0], want)
	}
	for _, step := range []string{"move it aside", "connect", "--as", "--readonly", "delete it"} {
		if !strings.Contains(lines[0], step) {
			t.Errorf("stderr = %q, want the conversion step %q", lines[0], step)
		}
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != legacyBody {
		t.Errorf("old store = %q, %v; want it byte-identical", raw, err)
	}
	entries, err := os.ReadDir(".jmdb")
	if err != nil {
		t.Fatalf("read .jmdb: %v", err)
	}
	if len(entries) != 1 {
		t.Errorf(".jmdb holds %v, want only the old store", entries)
	}
}

// TestLegacyStoreRefusalCoversWritePaths: connect and use reach the store through Save and
// SetActive, not through active(), so they need the same no_conn envelope and exit 3.
func TestLegacyStoreRefusalCoversWritePaths(t *testing.T) {
	setup(t)
	path := seedLegacy(t)

	for _, args := range [][]string{
		{"connect", "sqlite:///tmp/new.db", "--as", "new"},
		{"use", "prod"},
	} {
		stdout, stderr, code := run(t, args...)
		if code != 3 {
			t.Errorf("%v exit code = %d, want 3 (errs.Config)", args, code)
		}
		if stdout != "" {
			t.Errorf("%v stdout = %q, want empty", args, stdout)
		}
		if !strings.HasPrefix(stderr, "error:no_conn|previous-format store ") {
			t.Errorf("%v stderr = %q, want the no_conn refusal", args, stderr)
		}
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != legacyBody {
		t.Errorf("old store = %q, %v; want it byte-identical", raw, err)
	}
	if _, err := os.Stat(filepath.Join(".jmdb", "config.toml")); !os.IsNotExist(err) {
		t.Errorf("config.toml created despite the refusal: %v", err)
	}
}

// TestJMDBURLBeatsLegacyRefusal: JMDB_URL names the database directly, so a leftover old
// store must not block a command that never needs the store (FR-008).
func TestJMDBURLBeatsLegacyRefusal(t *testing.T) {
	setup(t)
	seedLegacy(t)
	t.Setenv("JMDB_URL", "sqlite:///tmp/env.db")

	stdout, stderr, code := run(t, "status")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.HasPrefix(stdout, "env|sqlite|") {
		t.Errorf("stdout = %q, want the env connection", stdout)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want no refusal", stderr)
	}
}

// TestLegacyStoreDoesNotBlockVersion: a command that never touches the store is not
// refused, so the operator can always read the version or the help.
func TestLegacyStoreDoesNotBlockVersion(t *testing.T) {
	setup(t)
	seedLegacy(t)

	for _, args := range [][]string{{"--version"}, {"help"}} {
		stdout, stderr, code := run(t, args...)
		if code != 0 || stderr != "" || stdout == "" {
			t.Errorf("%v = (%q, %q, %d), want a printed help or version and no refusal",
				args, stdout, stderr, code)
		}
	}
}
