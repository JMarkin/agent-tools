package cli_test

import (
	"regexp"
	"strings"
	"testing"
)

var (
	refusalLine = regexp.MustCompile(`^error:sql_error\|connection ".*" is read-only by configuration in ".*"$`)
	engineLine  = regexp.MustCompile(`^ {2}> `)
)

// readOnlyProd seeds a sqlite file and protects it, the way a user guards production.
func readOnlyProd(t *testing.T) {
	t.Helper()
	url := sqliteURL(t, "prod.db")
	connectSeeded(t, url, "prod")
	if _, stderr, code := run(t, "connect", url, "--as", "prod", "--readonly"); code != 0 {
		t.Fatalf("connect --readonly: code %d, stderr %q", code, stderr)
	}
}

// assertRefusal pins the two lines an agent parses: alias and config path first, the
// engine's own text second, nothing else.
func assertRefusal(t *testing.T, stderr string) {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(stderr, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("stderr = %q, want exactly 2 lines", stderr)
	}
	if !refusalLine.MatchString(lines[0]) {
		t.Errorf("first line = %q, want match for %v", lines[0], refusalLine)
	}
	want := `connection "prod" is read-only by configuration in ".jmdb/connections.json"`
	if !strings.Contains(lines[0], want) {
		t.Errorf("first line = %q, want it to contain %q", lines[0], want)
	}
	if !engineLine.MatchString(lines[1]) {
		t.Errorf("second line = %q, want it to start with %q", lines[1], "  > ")
	}
}

// TestContractRefusedWriteIsTwoLines: one refused statement prints nothing on stdout and
// exactly two lines on stderr, exiting with errs.SQL.
func TestContractRefusedWriteIsTwoLines(t *testing.T) {
	setup(t)
	readOnlyProd(t)

	stdout, stderr, code := run(t, "exec", "INSERT INTO users VALUES (3, 'carol')")
	if code != 12 {
		t.Errorf("exit code = %d, want 12 (errs.SQL), stderr %q", code, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	assertRefusal(t, stderr)
}

// TestContractMultiStatementKeepsEarlierRows: stdout holds the rows of the statements
// that succeeded; the refusal goes to stderr and stops the run.
func TestContractMultiStatementKeepsEarlierRows(t *testing.T) {
	setup(t)
	readOnlyProd(t)
	file := writeSQL(t, "multi.sql", "SELECT id FROM users ORDER BY id;\nINSERT INTO users VALUES (3, 'carol');\n")

	// --limit 0: an appended LIMIT would turn the INSERT into a syntax error first.
	stdout, stderr, code := run(t, "q", "--file", file, "--limit", "0")
	if want := "id\n1\n2\n"; stdout != want {
		t.Errorf("stdout = %q, want %q (earlier statements only)", stdout, want)
	}
	if code != 12 {
		t.Errorf("exit code = %d, want 12 (errs.SQL), stderr %q", code, stderr)
	}
	assertRefusal(t, stderr)
}

// TestContractWritableOutputUnchanged pins that a writable connection reads exactly as it
// did before the feature: three status fields, same rows, same table list.
func TestContractWritableOutputUnchanged(t *testing.T) {
	setup(t)
	url := sqliteURL(t, "dev.db")
	connectSeeded(t, url, "dev")

	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "status", args: []string{"status"}, want: "dev|sqlite|" + url + "\n"},
		{name: "query", args: []string{"q", "SELECT id, name FROM users ORDER BY id"}, want: "id,name\n1,alice\n2,bob\n"},
		{name: "tables", args: []string{"tables"}, want: "users\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stdout, stderr, code := run(t, test.args...)
			if code != 0 {
				t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
			}
			if stdout != test.want {
				t.Errorf("stdout = %q, want %q", stdout, test.want)
			}
			if stderr != "" {
				t.Errorf("stderr = %q, want empty", stderr)
			}
		})
	}
}
