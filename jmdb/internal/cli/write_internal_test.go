package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
	"github.com/spf13/cobra"
)

// TestSplitSQLComments pins that a skipped comment leaves one space, so tokens never glue.
func TestSplitSQLComments(t *testing.T) {
	for _, test := range []struct {
		name string
		text string
		want []string
	}{
		{name: "block-comment-glues", text: "SELECT/*c*/1", want: []string{"SELECT 1"}},
		{name: "optimizer-hint-dropped", text: "SELECT/*+ INDEX(users) */id FROM users", want: []string{"SELECT id FROM users"}},
		{name: "line-comment", text: "SELECT 1 -- tail\n", want: []string{"SELECT 1"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := splitSQL(test.text)
			if err != nil {
				t.Fatalf("splitSQL(%q): %v", test.text, err)
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("splitSQL(%q) = %q, want %q", test.text, got, test.want)
			}
		})
	}
}

// TestSplitSQLDollarQuoted pins that a $tag$...$tag$ or $$...$$ body stays one statement
// and the statements around it stay separate.
func TestSplitSQLDollarQuoted(t *testing.T) {
	t.Run("fixture", func(t *testing.T) {
		text, err := os.ReadFile(filepath.Join("..", "..", "testdata", "dollar-quoted.sql"))
		if err != nil {
			t.Fatalf("read fixture: %v", err)
		}
		want := []string{
			`CREATE FUNCTION bump() RETURNS int AS $$UPDATE counters SET n = n + 1; SELECT 1;$$ LANGUAGE sql`,
			`CREATE FUNCTION tagged() RETURNS text AS $body$SELECT 'semi; colon';$body$ LANGUAGE sql`,
			`INSERT INTO counters VALUES (1)`,
		}
		got, err := splitSQL(string(text))
		if err != nil {
			t.Fatalf("splitSQL(fixture): %v", err)
		}
		if !slices.Equal(got, want) {
			t.Errorf("splitSQL(fixture) = %q, want %q", got, want)
		}
	})

	for _, test := range []struct {
		name string
		text string
		want []string
	}{
		{name: "untagged", text: "SELECT $$a;b$$", want: []string{"SELECT $$a;b$$"}},
		{name: "tagged", text: "SELECT $body$a;b$body$", want: []string{"SELECT $body$a;b$body$"}},
		{name: "placeholder-is-not-a-dollar-quote", text: "SELECT $1; SELECT 2", want: []string{"SELECT $1", "SELECT 2"}},
		{name: "adjacent-bodies", text: "SELECT $$a$$, $$b;c$$", want: []string{"SELECT $$a$$, $$b;c$$"}},
		{name: "quote-inside-body", text: "SELECT $$it's; fine$$", want: []string{"SELECT $$it's; fine$$"}},
		{name: "body-then-statement", text: "SELECT $$a$$; SELECT 2", want: []string{"SELECT $$a$$", "SELECT 2"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := splitSQL(test.text)
			if err != nil {
				t.Fatalf("splitSQL(%q): %v", test.text, err)
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("splitSQL(%q) = %q, want %q", test.text, got, test.want)
			}
		})
	}
}

// TestSplitSQLUnterminatedDollarQuote pins that an unclosed body is a syntax failure, not a
// silent split, and that both file callers report it before any statement runs.
func TestSplitSQLUnterminatedDollarQuote(t *testing.T) {
	for _, text := range []string{"SELECT $$a;b", "SELECT $body$a;b", "SELECT 1; SELECT $$a"} {
		got, err := splitSQL(text)
		if err == nil {
			t.Errorf("splitSQL(%q) = %q, want an unterminated dollar-quote error", text, got)
			continue
		}
		if !strings.Contains(err.Error(), "unterminated dollar-quoted string") {
			t.Errorf("splitSQL(%q) error = %v, want it to name the unterminated body", text, err)
		}
	}

	path := filepath.Join(t.TempDir(), "broken.sql")
	if err := os.WriteFile(path, []byte("SELECT 1;\nSELECT $$a;b"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	for _, test := range []struct {
		name string
		run  func(t *testing.T, path string) error
	}{
		{
			name: "exec-file",
			run: func(t *testing.T, path string) error {
				cmd := newExecFileCmd()
				return cmd.RunE(cmd, []string{path})
			},
		},
		{
			name: "query-file",
			run: func(t *testing.T, path string) error {
				cmd := newQueryCmd("query", "Run a query")
				if err := cmd.Flags().Set("file", path); err != nil {
					t.Fatalf("set --file: %v", err)
				}
				return cmd.RunE(cmd, nil)
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := test.run(t, path)
			if err == nil {
				t.Fatal("want a syntax failure, got nil")
			}
			if code := dberr.Code(err); code != dberr.CodeSQL {
				t.Errorf("exit code %d, want %d (%v)", code, dberr.CodeSQL, err)
			}
		})
	}
}

// sourceCmd is a bare command whose standard input carries stdin SQL.
func sourceCmd(stdin string) *cobra.Command {
	cmd := &cobra.Command{}
	cmd.SetIn(strings.NewReader(stdin))
	return cmd
}

// writeFile drops SQL text into a temp file and returns its path.
func writeFile(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

// TestExecSourceFile pins that a file yields every statement, split by the shared splitter.
func TestExecSourceFile(t *testing.T) {
	path := writeFile(t, "two.sql", "-- leading comment\nINSERT INTO users VALUES (1, 'a;b');\n/* gap */\nDELETE FROM users WHERE id = 1;\n")
	got, err := sqlSource(sourceCmd(""), nil, path)
	if err != nil {
		t.Fatalf("sqlSource(--file %s) = %v, want two statements", path, err)
	}
	want := []string{"INSERT INTO users VALUES (1, 'a;b')", "DELETE FROM users WHERE id = 1"}
	if !slices.Equal(got, want) {
		t.Errorf("statements = %q, want %q", got, want)
	}
}

// TestExecSourceStdin pins that --file - reads standard input the same way.
func TestExecSourceStdin(t *testing.T) {
	got, err := sqlSource(sourceCmd("INSERT INTO users VALUES (1, 'a');\nINSERT INTO users VALUES (2, 'b')\n"), nil, "-")
	if err != nil {
		t.Fatalf("sqlSource(--file -) = %v, want two statements", err)
	}
	want := []string{"INSERT INTO users VALUES (1, 'a')", "INSERT INTO users VALUES (2, 'b')"}
	if !slices.Equal(got, want) {
		t.Errorf("statements = %q, want %q", got, want)
	}
}

// TestExecSourceInlineUnsplit pins today's inline contract: joined argv, never split.
func TestExecSourceInlineUnsplit(t *testing.T) {
	got, err := sqlSource(sourceCmd(""), []string{"INSERT", "INTO", "users", "VALUES", "(1);", "DELETE", "FROM", "users"}, "")
	if err != nil {
		t.Fatalf("sqlSource(inline) = %v", err)
	}
	want := []string{"INSERT INTO users VALUES (1); DELETE FROM users"}
	if !slices.Equal(got, want) {
		t.Errorf("statements = %q, want one unsplit %q", got, want)
	}
}

// TestExecSourceRefusals pins every input path that must execute nothing.
func TestExecSourceRefusals(t *testing.T) {
	for _, test := range []struct {
		name  string
		args  []string
		file  string
		stdin string
		want  string
	}{
		{name: "conflict", args: []string{"INSERT INTO users VALUES (1, 'x')"}, file: writeFile(t, "ok.sql", "SELECT 1;\n"), want: "--file and SQL arguments are exclusive"},
		{name: "no-input", want: "requires SQL or --file"},
		{name: "empty-file", file: writeFile(t, "empty.sql", "  \n;\n"), want: "empty SQL input"},
		{name: "comment-only", file: writeFile(t, "comments.sql", "-- nothing\n/* still nothing */\n"), want: "empty SQL input"},
		{name: "empty-stdin", file: "-", want: "empty SQL input"},
		{name: "missing-file", file: filepath.Join(t.TempDir(), "nope.sql"), want: "error:usage|"},
		{name: "directory", file: t.TempDir(), want: "error:usage|"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := sqlSource(sourceCmd(test.stdin), test.args, test.file)
			if err == nil {
				t.Fatalf("sqlSource = %q, want an error containing %q", got, test.want)
			}
			if got != nil {
				t.Errorf("statements = %q, want none", got)
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %q, want it to contain %q", err, test.want)
			}
		})
	}
}

// TestExecStatementsSums pins one affected count summed over the run, in order.
func TestExecStatementsSums(t *testing.T) {
	d := &fakeDriver{execAffected: map[string]int64{"INSERT a": 2, "INSERT b": 3}}
	total, err := execStatements(d, []string{"INSERT a", "INSERT b"})
	if err != nil || total != 5 {
		t.Errorf("execStatements = (%d, %v), want (5, nil)", total, err)
	}
	if want := []string{"Exec:INSERT a", "Exec:INSERT b"}; !slices.Equal(d.calls, want) {
		t.Errorf("driver calls = %q, want %q", d.calls, want)
	}
}

// TestExecStatementsStopsAtFailure pins that earlier statements ran, later ones did not,
// and that the driver error is reported as-is so no statement body can leak out.
func TestExecStatementsStopsAtFailure(t *testing.T) {
	const secret = "INSERT INTO users VALUES (1, 'sekret-value')"
	d := &fakeDriver{
		execAffected: map[string]int64{"INSERT first": 1},
		execErr:      map[string]error{secret: errBoom},
	}
	total, err := execStatements(d, []string{"INSERT first", secret, "INSERT last"})
	if total != 0 {
		t.Errorf("affected = %d, want 0 on failure", total)
	}
	if err == nil {
		t.Fatal("execStatements = nil, want the driver error")
	}
	if err.Error() != errBoom.Error() {
		t.Errorf("error = %q, want the driver error %q untouched", err, errBoom)
	}
	if strings.Contains(err.Error(), "sekret-value") {
		t.Errorf("error = %q, want it to hide the statement body", err)
	}
	if want := []string{"Exec:INSERT first", "Exec:" + secret}; !slices.Equal(d.calls, want) {
		t.Errorf("driver calls = %q, want %q (the first statement applied, the last never ran)", d.calls, want)
	}
}

// TestExecSourceLargeInput pins that a ~5000-statement file splits and runs whole.
func TestExecSourceLargeInput(t *testing.T) {
	const lines = 5000
	var text strings.Builder
	for i := 1; i <= lines; i++ {
		fmt.Fprintf(&text, "INSERT INTO users VALUES (%d, 'row %d');\n", i, i)
	}
	statements, err := sqlSource(sourceCmd(""), nil, writeFile(t, "large.sql", text.String()))
	if err != nil {
		t.Fatalf("sqlSource(large) = %v", err)
	}
	if len(statements) != lines {
		t.Fatalf("statements = %d, want %d", len(statements), lines)
	}
	if want := fmt.Sprintf("INSERT INTO users VALUES (%d, 'row %d')", lines, lines); statements[lines-1] != want {
		t.Errorf("last statement = %q, want %q", statements[lines-1], want)
	}
	d := &fakeDriver{execAffected: make(map[string]int64, lines)}
	for _, statement := range statements {
		d.execAffected[statement] = 1
	}
	total, err := execStatements(d, statements)
	if err != nil || total != lines {
		t.Errorf("execStatements = (%d, %v), want (%d, nil)", total, err, lines)
	}
	if len(d.calls) != lines {
		t.Errorf("driver calls = %d, want %d", len(d.calls), lines)
	}
}
