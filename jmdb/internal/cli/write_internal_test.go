package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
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
