package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// readOnlyStore writes a store with one read-only alias active: JMDB_URL is never
// read-only by design, so the file is the only way to reach a protected connection.
func readOnlyStore(t *testing.T, path string) {
	t.Helper()
	setup(t)
	data, err := json.Marshal(map[string]any{
		"connections": map[string]any{
			"ro": map[string]any{
				"url":      "sqlite://" + filepath.ToSlash(path),
				"driver":   "sqlite",
				"readonly": true,
			},
		},
		"active": "ro",
	})
	if err != nil {
		t.Fatalf("marshal store: %v", err)
	}
	if err := os.WriteFile(filepath.Join(".jmdb", "connections.json"), data, 0o600); err != nil {
		t.Fatalf("write store: %v", err)
	}
}

// assertReadOnlyRefusal pins the two-line contract the agent parses for alias.
func assertReadOnlyRefusal(t *testing.T, stderr, alias string) {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(stderr, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("stderr = %q, want 2 lines", stderr)
	}
	if want := `error:sql_error|connection "` + alias + `" is read-only by configuration in "`; !strings.HasPrefix(lines[0], want) {
		t.Errorf("first line = %q, want prefix %q", lines[0], want)
	}
	if !strings.HasPrefix(lines[1], "  > ") || !strings.Contains(strings.ToLower(lines[1]), "readonly") {
		t.Errorf("second line = %q, want the engine's read-only text behind \"  > \"", lines[1])
	}
}

// assertUnchanged proves the refused run left no row and no table behind.
func assertUnchanged(t *testing.T) {
	t.Helper()
	if stdout, stderr, code := run(t, "count", "users"); code != int(errs.OK) || stdout != "4\n" {
		t.Errorf("count users = %q, %q, %d; want 4 rows unchanged, stderr %q", stdout, stderr, code, stderr)
	}
	if stdout, stderr, code := run(t, "tables"); code != int(errs.OK) || stdout != "orders\nusers\n" {
		t.Errorf("tables = %q, %q, %d; want orders and users unchanged, stderr %q", stdout, stderr, code, stderr)
	}
}

// TestCLIReadOnlyQueryStopsAtFirstRefusal is T019 for q: the statements run in order, the
// first refusal ends the run, and stdout holds only what the earlier statements printed.
func TestCLIReadOnlyQueryStopsAtFirstRefusal(t *testing.T) {
	readOnlyStore(t, engineURL(t, sqliteSeedEnv))

	stdout, stderr, code := runIn(t,
		"SELECT name FROM users WHERE id = 1;\n"+
			"INSERT INTO users(id, name) VALUES (99, 'readonly');\n"+
			"SELECT 'after' AS marker;\n",
		// --limit 0 keeps q from appending LIMIT to the write statement.
		"q", "--file", "-", "--limit", "0")
	if code != int(errs.SQL) {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, errs.SQL, stderr)
	}
	if want := "name\nAlice\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	assertReadOnlyRefusal(t, stderr, "ro")
	assertUnchanged(t)
}

// TestCLIReadOnlyExecFileStopsAtFirstRefusal is T019 for exec-file. The statement after the
// refusal is a valid one, so a continued run would print its affected line: empty stdout is
// the proof that the loop stopped.
func TestCLIReadOnlyExecFileStopsAtFirstRefusal(t *testing.T) {
	readOnlyStore(t, engineURL(t, sqliteSeedEnv))

	script := filepath.Join(t.TempDir(), "script.sql")
	text := "PRAGMA query_only = OFF;\n" +
		"INSERT INTO users(id, name) VALUES (99, 'readonly');\n" +
		"SELECT 1;\n"
	if err := os.WriteFile(script, []byte(text), 0o600); err != nil {
		t.Fatalf("write script: %v", err)
	}

	stdout, stderr, code := run(t, "exec-file", script)
	if code != int(errs.SQL) {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, errs.SQL, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty: affected: is emitted only after every statement", stdout)
	}
	assertReadOnlyRefusal(t, stderr, "ro")
	assertUnchanged(t)
}
