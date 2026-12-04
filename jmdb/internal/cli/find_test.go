package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// findFixture connects a sqlite file holding two tables and one view.
func findFixture(t *testing.T) string {
	t.Helper()
	url := sqliteURL(t, "find.db")
	if _, stderr, code := run(t, "connect", url); code != 0 {
		t.Fatalf("connect: code %d, %q", code, stderr)
	}
	for _, statement := range []string{
		`CREATE TABLE orders(id INTEGER PRIMARY KEY, user_id INTEGER, total REAL)`,
		`CREATE TABLE users(id INTEGER PRIMARY KEY, name TEXT)`,
		`CREATE VIEW v_users AS SELECT id, name FROM users`,
	} {
		if _, stderr, code := run(t, "exec", statement); code != 0 {
			t.Fatalf("exec %q: code %d, %q", statement, code, stderr)
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Join(cwd, "find.db")
}

func TestFindMatches(t *testing.T) {
	setup(t)
	findFixture(t)
	runSteps(t, []step{
		{
			name: "tables-before-columns",
			args: []string{"find", "us"},
			wantOut: "kind,schema,object,column,type\n" +
				"table,,users,,\n" +
				"view,,v_users,,\n" +
				"column,,orders,user_id,INTEGER\n",
		},
		{
			name: "case-insensitive",
			args: []string{"find", "US"},
			wantOut: "kind,schema,object,column,type\n" +
				"table,,users,,\n" +
				"view,,v_users,,\n" +
				"column,,orders,user_id,INTEGER\n",
		},
		{
			name: "tables-only",
			args: []string{"find", "us", "--tables"},
			wantOut: "kind,schema,object,column,type\n" +
				"table,,users,,\n" +
				"view,,v_users,,\n",
		},
		{
			name:     "columns-only",
			args:     []string{"find", "us", "--columns"},
			wantOut:  "kind,schema,object,column,type\ncolumn,,orders,user_id,INTEGER\n",
			wantCode: 0,
		},
		{
			name:    "columns-only-skips-objects",
			args:    []string{"find", "users", "--columns"},
			wantOut: "kind,schema,object,column,type\n",
		},
	})
}

// TestFindOrder is the fixture where creation order and output order differ.
func TestFindOrder(t *testing.T) {
	setup(t)
	if _, stderr, code := run(t, "connect", sqliteURL(t, "order.db")); code != 0 {
		t.Fatalf("connect: code %d, %q", code, stderr)
	}
	for _, statement := range []string{
		`CREATE TABLE zebra(id INTEGER PRIMARY KEY, label TEXT)`,
		`CREATE TABLE apple(id INTEGER PRIMARY KEY, label TEXT)`,
	} {
		if _, stderr, code := run(t, "exec", statement); code != 0 {
			t.Fatalf("exec %q: code %d, %q", statement, code, stderr)
		}
	}
	runSteps(t, []step{{
		name: "sorted",
		args: []string{"find", "a"},
		wantOut: "kind,schema,object,column,type\n" +
			"table,,apple,,\n" +
			"table,,zebra,,\n" +
			"column,,apple,label,TEXT\n" +
			"column,,zebra,label,TEXT\n",
	}})
}

func TestFindFormats(t *testing.T) {
	setup(t)
	findFixture(t)
	csvBody := "table,,users,,\nview,,v_users,,\n"
	tsvBody := "table\t\tusers\t\t\nview\t\tv_users\t\t\n"
	jsonBody := `{"kind":"table","schema":"","object":"users","column":"","type":""},` +
		`{"kind":"view","schema":"","object":"v_users","column":"","type":""}`
	jsonlBody := "{\"kind\":\"table\",\"schema\":\"\",\"object\":\"users\",\"column\":\"\",\"type\":\"\"}\n" +
		"{\"kind\":\"view\",\"schema\":\"\",\"object\":\"v_users\",\"column\":\"\",\"type\":\"\"}\n"
	runSteps(t, []step{
		{name: "csv", args: []string{"find", "us", "--tables"}, wantOut: "kind,schema,object,column,type\n" + csvBody},
		{name: "tsv", args: []string{"find", "us", "--tables", "-f", "tsv"}, wantOut: "kind\tschema\tobject\tcolumn\ttype\n" + tsvBody},
		{name: "json", args: []string{"find", "us", "--tables", "-f", "json"}, wantOut: "[" + jsonBody + "]\n"},
		{name: "jsonl", args: []string{"find", "us", "--tables", "-f", "jsonl"}, wantOut: jsonlBody},
		{
			name:            "pretty",
			args:            []string{"find", "us", "--tables", "-f", "json", "--pretty"},
			wantOutContains: "\"object\": \"v_users\"",
		},
	})
}

func TestFindEmptyResult(t *testing.T) {
	setup(t)
	findFixture(t)
	runSteps(t, []step{
		{name: "csv", args: []string{"find", "zzz"}, wantOut: "kind,schema,object,column,type\n"},
		{name: "json", args: []string{"find", "zzz", "-f", "json"}, wantOut: "[]\n"},
		{name: "jsonl", args: []string{"find", "zzz", "-f", "jsonl"}, wantOut: "\n"},
	})
}

func TestFindLimit(t *testing.T) {
	setup(t)
	findFixture(t)
	runSteps(t, []step{
		{
			name:     "cut",
			args:     []string{"find", "e", "--tables", "--limit", "2"},
			wantOut:  "kind,schema,object,column,type\ntable,,orders,,\ntable,,users,,\n",
			wantErr:  "note:rows 2+ (limit)\n",
			wantCode: 0,
		},
		{
			name:    "unlimited",
			args:    []string{"find", "e", "--tables", "--limit", "0"},
			wantOut: "kind,schema,object,column,type\ntable,,orders,,\ntable,,users,,\nview,,v_users,,\n",
		},
	})
}

// TestFindLiteralWildcards keeps % _ * literal: no wildcard semantics leaks in from SQL.
func TestFindLiteralWildcards(t *testing.T) {
	setup(t)
	if _, stderr, code := run(t, "connect", sqliteURL(t, "wild.db")); code != 0 {
		t.Fatalf("connect: code %d, %q", code, stderr)
	}
	for _, statement := range []string{
		`CREATE TABLE "pct%orders"(id INTEGER PRIMARY KEY)`,
		`CREATE TABLE "under_score"(id INTEGER PRIMARY KEY)`,
		`CREATE TABLE "star*name"(id INTEGER PRIMARY KEY)`,
	} {
		if _, stderr, code := run(t, "exec", statement); code != 0 {
			t.Fatalf("exec %q: code %d, %q", statement, code, stderr)
		}
	}
	runSteps(t, []step{
		{
			name:    "percent",
			args:    []string{"find", "%"},
			wantOut: "kind,schema,object,column,type\ntable,,pct%orders,,\n",
		},
		{
			name:    "underscore",
			args:    []string{"find", "_"},
			wantOut: "kind,schema,object,column,type\ntable,,under_score,,\n",
		},
		{
			name:    "star",
			args:    []string{"find", "*"},
			wantOut: "kind,schema,object,column,type\ntable,,star*name,,\n",
		},
	})
}

func TestFindUsageErrors(t *testing.T) {
	setup(t)
	findFixture(t)
	runSteps(t, []step{
		{
			name:     "missing-pattern",
			args:     []string{"find"},
			wantErr:  "error:usage|accepts 1 arg(s), received 0\n",
			wantCode: 2,
		},
		{
			name:     "two-patterns",
			args:     []string{"find", "a", "b"},
			wantErr:  "error:usage|accepts 1 arg(s), received 2\n",
			wantCode: 2,
		},
		{
			name:     "both-restrictions",
			args:     []string{"find", "us", "--tables", "--columns"},
			wantErr:  "error:usage|--tables and --columns are exclusive\n",
			wantCode: 2,
		},
		{
			name:     "unknown-format",
			args:     []string{"find", "us", "-f", "yaml"},
			wantErr:  "error:usage|invalid format: yaml\n",
			wantCode: 2,
		},
		{
			name:     "pretty-csv",
			args:     []string{"find", "us", "--pretty"},
			wantErr:  "error:usage|--pretty requires -f json or -f jsonl\n",
			wantCode: 2,
		},
	})
}

func TestFindWithoutConnection(t *testing.T) {
	setup(t)
	runSteps(t, []step{{
		name:     "no-conn",
		args:     []string{"find", "us"},
		wantErr:  "error:no_conn|no config at .jmdb/config.toml\nhint: run jmdb config init to create it\n",
		wantCode: 3,
	}})
}

// TestFindIsReadOnly proves the command issues catalog reads only: an inserting or
// updating statement would rewrite the sqlite file, header counters included.
func TestFindIsReadOnly(t *testing.T) {
	setup(t)
	path := findFixture(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read before: %v", err)
	}
	stdout, stderr, code := run(t, "find", "e")
	if code != 0 {
		t.Fatalf("find: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read after: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("find rewrote %s: %d bytes before, %d after", path, len(before), len(after))
	}
}
