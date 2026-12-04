package cli_test

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/cli"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

// setup isolates one test: a fresh cwd with a local store, so the real ~/.jmdb
// and a leaked JMDB_URL cannot reach in. No controlling terminal is available, so
// a missing store never starts a prompt.
func setup(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("JMDB_URL", "")
	t.Setenv("JMDB_CONFIG", "")
	prev := libconfig.Promptable
	libconfig.Promptable = func() bool { return false }
	t.Cleanup(func() { libconfig.Promptable = prev })
	if err := os.Mkdir(".jmdb", 0o755); err != nil {
		t.Fatalf("mkdir .jmdb: %v", err)
	}
}

// run executes the CLI in-process with an empty standard input.
func run(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	return runIn(t, "", args...)
}

// runIn executes the CLI in-process, feeding stdin as its standard input.
func runIn(t *testing.T, stdin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = cli.ExecuteArgs(args, strings.NewReader(stdin), &out, &errOut)
	return out.String(), errOut.String(), code
}

// sqliteURL builds a URL the way a user would: absolute path, forward slashes.
func sqliteURL(t *testing.T, name string) string {
	t.Helper()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return "sqlite://" + filepath.ToSlash(filepath.Join(cwd, name))
}

type step struct {
	name            string
	args            []string
	wantOut         string
	wantOutContains string
	wantErr         string
	wantErrContains string
	wantCode        int
}

func runSteps(t *testing.T, steps []step) {
	t.Helper()
	for _, test := range steps {
		t.Run(test.name, func(t *testing.T) {
			stdout, stderr, code := run(t, test.args...)
			if code != test.wantCode {
				t.Errorf("exit code = %d, want %d (stdout %q, stderr %q)", code, test.wantCode, stdout, stderr)
			}
			if test.wantOutContains != "" {
				if !strings.Contains(stdout, test.wantOutContains) {
					t.Errorf("stdout = %q, want it to contain %q", stdout, test.wantOutContains)
				}
			} else if stdout != test.wantOut {
				t.Errorf("stdout = %q, want %q", stdout, test.wantOut)
			}
			if test.wantErrContains != "" {
				if !strings.Contains(stderr, test.wantErrContains) {
					t.Errorf("stderr = %q, want it to contain %q", stderr, test.wantErrContains)
				}
			} else if stderr != test.wantErr {
				t.Errorf("stderr = %q, want %q", stderr, test.wantErr)
			}
		})
	}
}

func TestNoArgs(t *testing.T) {
	setup(t)
	stdout, stderr, code := run(t)
	if code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	if want := "error:usage|no command\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	// The full cobra help text is not pinned: only the parts the user relies on.
	for _, want := range []string{"Usage:", "Available Commands:", "connect", "explain"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout)
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	setup(t)
	stdout, stderr, code := run(t, "bogus")
	if code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	if want := "error:usage|unknown command \"bogus\" for \"jmdb\"\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
}

func TestStatusWithoutConnection(t *testing.T) {
	setup(t)
	stdout, stderr, code := run(t, "status")
	if code != 3 {
		t.Errorf("exit code = %d, want 3", code)
	}
	if want := "error:no_conn|no config at .jmdb/config.toml\nhint: run jmdb config init to create it\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	// Without a terminal nothing is created and nothing may be added to the directory.
	entries, err := os.ReadDir(".jmdb")
	if err != nil {
		t.Fatalf("read .jmdb: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf(".jmdb holds %v, want it empty", entries)
	}
}

func TestCommands(t *testing.T) {
	setup(t)
	dbURL := sqliteURL(t, "test.db")
	otherURL := sqliteURL(t, "other.db")
	seedFile := filepath.Join(t.TempDir(), "seed.sql")
	seed := "-- leading comment\n" +
		"CREATE TABLE notes(id INTEGER PRIMARY KEY, body TEXT);\n" +
		"/* block ; comment */\n" +
		"INSERT INTO notes VALUES (1, 'a;b');\n" +
		"INSERT INTO notes VALUES (2, 'it''s');\n"
	if err := os.WriteFile(seedFile, []byte(seed), 0o644); err != nil {
		t.Fatalf("write seed.sql: %v", err)
	}
	singleFile := filepath.Join(t.TempDir(), "single.sql")
	if err := os.WriteFile(singleFile, []byte("INSERT INTO notes VALUES (3, 'x;y');\n"), 0o644); err != nil {
		t.Fatalf("write single.sql: %v", err)
	}

	runSteps(t, []step{
		{name: "connect", args: []string{"connect", dbURL}, wantOut: "connected:test\n"},
		{name: "connect-as", args: []string{"connect", otherURL, "--as", "second"}, wantOut: "connected:second\n"},
		{name: "status-saved", args: []string{"status"}, wantOut: "second|sqlite|" + otherURL + "\n"},
		{name: "use", args: []string{"use", "test"}, wantOut: "active:test\n"},
		{
			name:     "use-missing",
			args:     []string{"use", "nope"},
			wantErr:  "error:not_found|connection 'nope' not found\n",
			wantCode: 4,
		},
		{name: "status-active", args: []string{"status"}, wantOut: "test|sqlite|" + dbURL + "\n"},
		{name: "tables-empty", args: []string{"tables"}, wantOut: ""},
		{
			name:     "exec-create",
			args:     []string{"exec", "CREATE TABLE users(id INTEGER PRIMARY KEY, name TEXT)"},
			wantOut:  "affected:0\n",
			wantCode: 0,
		},
		{name: "exec-insert", args: []string{"exec", "INSERT INTO users VALUES (1, 'alice'), (2, 'bob')"}, wantOut: "affected:2\n"},
		{
			name:    "exec-fk-table",
			args:    []string{"exec", "CREATE TABLE orders(id INTEGER PRIMARY KEY, user_id INTEGER REFERENCES users(id), note TEXT)"},
			wantOut: "affected:0\n",
		},
		{name: "exec-index", args: []string{"exec", "CREATE INDEX idx_orders_user ON orders(user_id)"}, wantOut: "affected:0\n"},
		{name: "tables", args: []string{"tables"}, wantOut: "orders\nusers\n"},
		{name: "schema-all", args: []string{"schema"}, wantOut: "orders(id:INTEGER PK, user_id:INTEGER FK->users.id, note:TEXT)\nusers(id:INTEGER PK, name:TEXT)\n"},
		{name: "schema-one", args: []string{"schema", "users"}, wantOut: "users(id:INTEGER PK, name:TEXT)\n"},
		{name: "describe", args: []string{"describe", "orders"}, wantOut: "rows:0\nindex:idx_orders_user(user_id)\nfk:user_id->users.id\n"},
		{name: "indexes", args: []string{"indexes", "orders"}, wantOut: "idx_orders_user(user_id)\n"},
		{name: "fks", args: []string{"fks", "orders"}, wantOut: "user_id->users.id\n"},
		{name: "query-json", args: []string{"q", "SELECT id, name FROM users ORDER BY id", "-f", "json"}, wantOut: `[{"id":1,"name":"alice"},{"id":2,"name":"bob"}]` + "\n"},
		{
			name:    "query-json-pretty",
			args:    []string{"q", "SELECT id, name FROM users ORDER BY id", "-f", "json", "--pretty"},
			wantOut: "[\n  {\n    \"id\": 1,\n    \"name\": \"alice\"\n  },\n  {\n    \"id\": 2,\n    \"name\": \"bob\"\n  }\n]\n",
		},
		{
			name:     "query-pretty-needs-json",
			args:     []string{"q", "SELECT id FROM users", "--pretty"},
			wantErr:  "error:usage|--pretty requires -f json or -f jsonl\n",
			wantCode: 2,
		},
		{
			name:    "query-limit",
			args:    []string{"q", "SELECT id FROM users ORDER BY id", "--limit", "1"},
			wantOut: "id\n1\n",
			wantErr: "note:rows 1+ (limit)\n",
		},
		{
			name:    "query-null-marker",
			args:    []string{"q", "SELECT NULL AS a, '' AS b"},
			wantOut: "a,b\n\\N,\n",
		},
		{name: "query-limit-zero", args: []string{"query", "SELECT id FROM users ORDER BY id", "--limit", "0"}, wantOut: "id\n1\n2\n"},
		{name: "query-limit-existing", args: []string{"q", "SELECT id FROM users ORDER BY id LIMIT 1", "--limit", "100"}, wantOut: "id\n1\n"},
		{name: "query-trailing-semicolon", args: []string{"q", "SELECT 1;"}, wantOut: "1\n1\n"},
		{name: "query-semicolon-literal", args: []string{"q", "SELECT ';' AS x"}, wantOut: "x\n;\n"},
		{name: "query-limit-semicolon", args: []string{"q", "SELECT id FROM users ORDER BY id LIMIT 1;", "--limit", "100"}, wantOut: "id\n1\n"},
		{name: "query-limit-inline", args: []string{"q", "SELECT 1 LIMIT 5"}, wantOut: "1\n1\n"},
		{
			name:    "query-limit-offset",
			args:    []string{"q", "SELECT id FROM users ORDER BY id LIMIT 1 OFFSET 1", "--limit", "100"},
			wantOut: "id\n2\n",
		},
		{
			name:    "query-limit-trailing-comment",
			args:    []string{"q", "SELECT id FROM users ORDER BY id LIMIT 1 -- tail", "--limit", "100"},
			wantOut: "id\n1\n",
		},
		{
			name:    "query-appended-limit-before-comment",
			args:    []string{"q", "SELECT id FROM users ORDER BY id -- tail", "--limit", "1"},
			wantOut: "id\n1\n",
			wantErr: "note:rows 1+ (limit)\n",
		},
		{name: "query-tsv", args: []string{"q", "SELECT id, name FROM users ORDER BY id", "-f", "tsv"}, wantOut: "id\tname\n1\talice\n2\tbob\n"},
		{name: "count", args: []string{"count", "users"}, wantOut: "2\n"},
		{name: "count-where", args: []string{"count", "users", "id > 1"}, wantOut: "1\n"},
		{
			name:            "count-unknown-table",
			args:            []string{"count", "nosuch"},
			wantErrContains: "error:not_found|",
			wantCode:        4,
		},
		{name: "exec-file", args: []string{"exec-file", seedFile}, wantOut: "affected:2\n"},
		{name: "exec-file-tables", args: []string{"tables"}, wantOut: "notes\norders\nusers\n"},
		{name: "exec-file-literals", args: []string{"q", "SELECT * FROM notes ORDER BY id", "-f", "jsonl"}, wantOut: "{\"id\":1,\"body\":\"a;b\"}\n{\"id\":2,\"body\":\"it's\"}\n"},
		{name: "exec-file-single", args: []string{"exec-file", singleFile}, wantOut: "affected:1\n"},
		{name: "exec-file-single-literal", args: []string{"q", "SELECT body FROM notes WHERE id = 3", "-f", "jsonl"}, wantOut: "{\"body\":\"x;y\"}\n"},
		{
			name:            "exec-file-missing",
			args:            []string{"exec-file", "nope.sql"},
			wantErrContains: "error:usage|",
			wantCode:        2,
		},
		{name: "explain", args: []string{"explain", "SELECT * FROM users"}, wantOut: "SCAN users\n"},
		{
			name:            "explain-index",
			args:            []string{"explain", "SELECT * FROM orders WHERE user_id = 1"},
			wantOutContains: "SEARCH orders USING",
			wantCode:        0,
		},
		{
			name:     "unsupported-driver",
			args:     []string{"connect", "mysql://localhost/db"},
			wantErr:  "error:conn_error|unsupported database url: \"mysql://localhost/db\"\n",
			wantCode: 13,
		},
		{
			name:     "query-without-sql",
			args:     []string{"q"},
			wantErr:  "error:usage|requires SQL or --file\n",
			wantCode: 2,
		},
		{
			name:     "connect-without-url",
			args:     []string{"connect"},
			wantErr:  "error:usage|accepts 1 arg(s), received 0\n",
			wantCode: 2,
		},
	})
}

// writeSQL writes one SQL file into a temp dir and returns its path.
func writeSQL(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

// connectSeed connects a fresh sqlite file and fills a two-row users table.
func connectSeed(t *testing.T) {
	t.Helper()
	if _, stderr, code := run(t, "connect", sqliteURL(t, "seed.db")); code != 0 {
		t.Fatalf("connect: code %d, %q", code, stderr)
	}
	for _, statement := range []string{
		"CREATE TABLE users(id INTEGER PRIMARY KEY, name TEXT)",
		"INSERT INTO users VALUES (1, 'alice'), (2, 'bob')",
	} {
		if _, stderr, code := run(t, "exec", statement); code != 0 {
			t.Fatalf("exec %q: code %d, %q", statement, code, stderr)
		}
	}
}

// countingReader flags any read, proving the resolver never touched stdin.
type countingReader struct{ read bool }

func (r *countingReader) Read([]byte) (int, error) {
	r.read = true
	return 0, io.EOF
}

// TestQueryFromFile pins the file form to the inline form byte for byte.
func TestQueryFromFile(t *testing.T) {
	setup(t)
	connectSeed(t)
	for _, sql := range []string{
		"SELECT 1",
		"SELECT 1;",
		"SELECT 'a;b' AS x",
		"SELECT id FROM users ORDER BY id",
	} {
		t.Run(sql, func(t *testing.T) {
			wantOut, wantErr, wantCode := run(t, "q", sql)
			stdout, stderr, code := run(t, "q", "--file", writeSQL(t, "query.sql", sql+"\n"))
			if stdout != wantOut || stderr != wantErr || code != wantCode {
				t.Errorf("--file = (%q, %q, %d), inline = (%q, %q, %d)", stdout, stderr, code, wantOut, wantErr, wantCode)
			}
		})
	}
}

// TestQueryFileErrors: exit 2 and no connection, so no_conn (3) would reveal a leak.
func TestQueryFileErrors(t *testing.T) {
	setup(t)
	empty := writeSQL(t, "empty.sql", "  \n-- nothing\n")
	runSteps(t, []step{
		{
			name:     "file-and-args",
			args:     []string{"q", "--file", empty, "SELECT 1"},
			wantErr:  "error:usage|--file and SQL arguments are exclusive\n",
			wantCode: 2,
		},
		{name: "missing", args: []string{"q", "--file", "nope.sql"}, wantErrContains: "error:usage|", wantCode: 2},
		{name: "directory", args: []string{"q", "--file", t.TempDir()}, wantErrContains: "error:usage|", wantCode: 2},
		{name: "empty", args: []string{"q", "--file", empty}, wantErr: "error:usage|empty SQL input\n", wantCode: 2},
	})
}

// TestQueryFromFileFlags checks that every output flag behaves the same off a file.
func TestQueryFromFileFlags(t *testing.T) {
	setup(t)
	connectSeed(t)
	two := writeSQL(t, "two.sql", "SELECT id FROM users ORDER BY id;\nSELECT id FROM users ORDER BY id;\n")
	stdout, stderr, code := run(t, "q", "--file", two, "--limit", "1")
	if want := "id\n1\nid\n1\n"; code != 0 || stdout != want || stderr != "note:rows 1+ (limit)\nnote:rows 1+ (limit)\n" {
		t.Errorf("per-statement limit = (%q, %q, %d), want (%q, two notes, 0)", stdout, stderr, code, want)
	}
	one := writeSQL(t, "one.sql", "SELECT id, name FROM users ORDER BY id\n")
	for _, flags := range [][]string{{"-f", "jsonl"}, {"-f", "jsonl", "--pretty"}, {"-f", "json"}} {
		wantOut, wantErr, wantCode := run(t, append([]string{"q", "SELECT id, name FROM users ORDER BY id"}, flags...)...)
		stdout, stderr, code := run(t, append([]string{"q", "--file", one}, flags...)...)
		if stdout != wantOut || stderr != wantErr || code != wantCode {
			t.Errorf("%v off a file = (%q, %q, %d), inline = (%q, %q, %d)", flags, stdout, stderr, code, wantOut, wantErr, wantCode)
		}
	}
}

// TestQueryFromStdin compares the pipe form with the file form and pins empty input.
func TestQueryFromStdin(t *testing.T) {
	setup(t)
	connectSeed(t)
	sql := "SELECT id FROM users ORDER BY id\n"
	wantOut, wantErr, wantCode := run(t, "q", "--file", writeSQL(t, "stdin.sql", sql))
	stdout, stderr, code := runIn(t, sql, "q", "--file", "-")
	if stdout != wantOut || stderr != wantErr || code != wantCode {
		t.Errorf("--file - = (%q, %q, %d), file = (%q, %q, %d)", stdout, stderr, code, wantOut, wantErr, wantCode)
	}
	stdout, stderr, code = runIn(t, "", "q", "--file", "-")
	if stdout != "" || stderr != "error:usage|empty SQL input\n" || code != 2 {
		t.Errorf("empty stdin = (%q, %q, %d), want a usage error", stdout, stderr, code)
	}
}

// TestQueryWithoutSourceSkipsStdin pins that a missing source fails before any read.
func TestQueryWithoutSourceSkipsStdin(t *testing.T) {
	setup(t)
	stdin := &countingReader{}
	var out, errOut bytes.Buffer
	code := cli.ExecuteArgs([]string{"q"}, stdin, &out, &errOut)
	if want := "error:usage|requires SQL or --file\n"; code != 2 || errOut.String() != want || stdin.read {
		t.Errorf("code %d, stderr %q, stdin read %v; want 2, %q, false", code, errOut.String(), stdin.read, want)
	}
}

// TestExplainFromFileAndStdin pins both input forms to the inline form.
func TestExplainFromFileAndStdin(t *testing.T) {
	setup(t)
	connectSeed(t)
	for _, sql := range []string{
		"SELECT * FROM users\n",
		"SELECT * FROM users WHERE id = 1\n",
	} {
		t.Run(sql, func(t *testing.T) {
			wantOut, wantErr, wantCode := run(t, "explain", sql)
			stdout, stderr, code := run(t, "explain", "--file", writeSQL(t, "explain.sql", sql))
			if stdout != wantOut || stderr != wantErr || code != wantCode {
				t.Errorf("--file = (%q, %q, %d), inline = (%q, %q, %d)", stdout, stderr, code, wantOut, wantErr, wantCode)
			}
			stdout, stderr, code = runIn(t, sql, "explain", "--file", "-")
			if stdout != wantOut || stderr != wantErr || code != wantCode {
				t.Errorf("--file - = (%q, %q, %d), inline = (%q, %q, %d)", stdout, stderr, code, wantOut, wantErr, wantCode)
			}
		})
	}
}

// TestExplainMultiStatement prints one plan block per statement, in file order.
func TestExplainMultiStatement(t *testing.T) {
	setup(t)
	connectSeed(t)
	first, _, _ := run(t, "explain", "SELECT * FROM users")
	second, _, _ := run(t, "explain", "SELECT * FROM users WHERE id = 1")
	if first == second {
		t.Fatalf("plans are identical (%q), order cannot be checked", first)
	}
	file := writeSQL(t, "multi.sql", "SELECT * FROM users;\nSELECT * FROM users WHERE id = 1;\n")
	stdout, stderr, code := run(t, "explain", "--file", file)
	if want := first + second; code != 0 || stdout != want || stderr != "" {
		t.Errorf("two plans = (%q, %q, %d), want (%q, empty, 0)", stdout, stderr, code, want)
	}
}

// TestQueryMultiStatement pins file order and that a mid-file failure keeps earlier output.
func TestQueryMultiStatement(t *testing.T) {
	setup(t)
	connectSeed(t)
	two := writeSQL(t, "multi.sql", "SELECT id FROM users ORDER BY id;\nSELECT name FROM users ORDER BY id;\n")
	stdout, stderr, code := run(t, "q", "--file", two)
	if want := "id\n1\n2\nname\nalice\nbob\n"; code != 0 || stdout != want || stderr != "" {
		t.Errorf("two statements = (%q, %q, %d), want two blocks in order", stdout, stderr, code)
	}
	broken := writeSQL(t, "broken.sql", "SELECT id FROM users ORDER BY id;\nSELECT * FROM users WHERE (;\n")
	stdout, stderr, code = run(t, "q", "--file", broken)
	if want := "id\n1\n2\n"; code != 12 || stdout != want || !strings.HasPrefix(stderr, "error:sql_error|") {
		t.Errorf("invalid second statement = (%q, %q, %d), want the first block and sql_error 12", stdout, stderr, code)
	}
}

// TestQueryMultiStatementFormats rejects json for several statements, keeps jsonl one line per row.
func TestQueryMultiStatementFormats(t *testing.T) {
	setup(t)
	connectSeed(t)
	two := writeSQL(t, "multi.sql", "SELECT id FROM users ORDER BY id;\nSELECT id FROM users ORDER BY id;\n")
	stdout, stderr, code := run(t, "q", "--file", two, "-f", "json")
	if want := "error:usage|-f json supports one statement, use -f jsonl\n"; code != 2 || stderr != want || stdout != "" {
		t.Errorf("json = (%q, %q, %d), want (%q, 2)", stdout, stderr, code, want)
	}
	stdout, stderr, code = run(t, "q", "--file", two, "-f", "jsonl")
	if want := "{\"id\":1}\n{\"id\":2}\n{\"id\":1}\n{\"id\":2}\n"; code != 0 || stdout != want || stderr != "" {
		t.Errorf("jsonl = (%q, %q, %d), want (%q, empty, 0)", stdout, stderr, code, want)
	}
}

func TestSample(t *testing.T) {
	setup(t)
	if _, stderr, code := run(t, "connect", sqliteURL(t, "sample.db")); code != 0 {
		t.Fatalf("connect: code %d, %q", code, stderr)
	}
	for _, statement := range []string{
		"CREATE TABLE users(id INTEGER PRIMARY KEY, name TEXT)",
		"INSERT INTO users VALUES (1, 'alice'), (2, 'bob')",
	} {
		if _, stderr, code := run(t, "exec", statement); code != 0 {
			t.Fatalf("exec %q: code %d, %q", statement, code, stderr)
		}
	}

	stdout, stderr, code := run(t, "sample", "users", "5")
	if code != 0 || stderr != "" {
		t.Fatalf("sample: code %d, stderr %q", code, stderr)
	}
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	if len(lines) != 3 || lines[0] != "id,name" {
		t.Fatalf("sample output = %q, want header plus two rows", stdout)
	}
	// ORDER BY RANDOM() shuffles the rows; only the set is predictable.
	rows := append([]string(nil), lines[1:]...)
	sort.Strings(rows)
	if want := []string{"1,alice", "2,bob"}; strings.Join(rows, "|") != strings.Join(want, "|") {
		t.Errorf("sample rows = %q, want %q", rows, want)
	}
}

// TestBudgetEnv covers JMDB_BUDGET: rendered output is cut at whole rows and the note
// goes to stderr so stdout stays parseable.
func TestBudgetEnv(t *testing.T) {
	setup(t)
	t.Setenv("JMDB_URL", sqliteURL(t, "budget.db"))
	t.Setenv("JMDB_BUDGET", "8")

	runSteps(t, []step{
		{name: "exec-create", args: []string{"exec", "CREATE TABLE t(x INTEGER)"}, wantOut: "affected:0\n"},
		{name: "exec-fill", args: []string{"exec", "INSERT INTO t VALUES (1),(2),(3),(4),(5)"}, wantOut: "affected:5\n"},
		{
			name:    "q",
			args:    []string{"q", "SELECT x FROM t ORDER BY x"},
			wantOut: "x\n1\n2\n3\n",
			wantErr: "note:rows 3/5 (budget)\n",
		},
		{
			name:    "json-stays-valid",
			args:    []string{"q", "SELECT x FROM t ORDER BY x", "-f", "json"},
			wantOut: `[{"x":1}]` + "\n",
			wantErr: "note:rows 1/5 (budget)\n",
		},
	})
}

// connectWide connects a fresh sqlite file and fills t(id) with more rows than the default limit.
func connectWide(t *testing.T) {
	t.Helper()
	if _, stderr, code := run(t, "connect", sqliteURL(t, "wide.db")); code != 0 {
		t.Fatalf("connect: code %d, %q", code, stderr)
	}
	statements := []string{
		"CREATE TABLE t(id INTEGER PRIMARY KEY)",
		"WITH RECURSIVE c(value) AS (SELECT 1 UNION ALL SELECT value + 1 FROM c WHERE value < 30)" +
			" INSERT INTO t(id) SELECT value FROM c",
	}
	for _, statement := range statements {
		if _, stderr, code := run(t, "exec", statement); code != 0 {
			t.Fatalf("exec %q: code %d, %q", statement, code, stderr)
		}
	}
}

// TestQueryLimitSuffix pins that a statement carrying its own LIMIT is not cut at the default
// 20, with or without a trailing semicolon.
func TestQueryLimitSuffix(t *testing.T) {
	setup(t)
	connectWide(t)
	for _, sql := range []string{
		"SELECT id FROM t ORDER BY id LIMIT 25",
		"SELECT id FROM t ORDER BY id LIMIT 25;",
	} {
		t.Run(sql, func(t *testing.T) {
			stdout, stderr, code := run(t, "q", sql)
			if code != 0 || stderr != "" {
				t.Fatalf("code %d, stderr %q, want no note and code 0", code, stderr)
			}
			if rows := strings.Count(stdout, "\n") - 1; rows != 25 {
				t.Errorf("rows = %d, want 25 (stdout %q)", rows, stdout)
			}
		})
	}
}

// TestBudgetSharedAcrossStatements pins JMDB_BUDGET as a per-invocation cap: the second
// statement gets what the first left, and the skipped statements are reported once.
func TestBudgetSharedAcrossStatements(t *testing.T) {
	setup(t)
	t.Setenv("JMDB_URL", sqliteURL(t, "budget.db"))
	t.Setenv("JMDB_BUDGET", "12")
	for _, statement := range []string{
		"CREATE TABLE t(x INTEGER)",
		"INSERT INTO t VALUES (1),(2),(3),(4),(5)",
	} {
		if _, stderr, code := run(t, "exec", statement); code != 0 {
			t.Fatalf("exec %q: code %d, %q", statement, code, stderr)
		}
	}
	two := writeSQL(t, "two.sql", "SELECT x FROM t ORDER BY x;\nSELECT x FROM t ORDER BY x;\n")
	stdout, stderr, code := run(t, "q", "--file", two)
	if want := "x\n1\n2\n3\n4\n5\n"; code != 0 || stdout != want {
		t.Fatalf("stdout = (%q, %q, %d), want (%q, empty stderr, 0)", stdout, stderr, code, want)
	}
	if want := "note:budget spent, 1 statements skipped\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestBudgetEnvInvalid(t *testing.T) {
	setup(t)
	t.Setenv("JMDB_URL", sqliteURL(t, "budget.db"))
	t.Setenv("JMDB_BUDGET", "lots")

	stdout, stderr, code := run(t, "q", "SELECT 1")
	if code != 2 || stderr != "error:usage|invalid JMDB_BUDGET: lots\n" || stdout != "" {
		t.Errorf("code %d, stdout %q, stderr %q, want a usage error and no output", code, stdout, stderr)
	}
}

// TestEnvURL covers the JMDB_URL override: it beats the saved alias.
func TestEnvURL(t *testing.T) {
	setup(t)
	dbURL := sqliteURL(t, "env.db")
	t.Setenv("JMDB_URL", dbURL)

	runSteps(t, []step{
		{name: "status-env", args: []string{"status"}, wantOut: "env|sqlite|" + dbURL + "\n"},
		{name: "exec-create", args: []string{"exec", "CREATE TABLE t(x INTEGER)"}, wantOut: "affected:0\n"},
		{name: "tables", args: []string{"tables"}, wantOut: "t\n"},
		{name: "schema", args: []string{"schema", "t"}, wantOut: "t(x:INTEGER)\n"},
	})
}

// TestWriteAndSchemaContract pins the output text and exit codes of the write and
// schema commands, so a later input-source change must keep them.
func TestWriteAndSchemaContract(t *testing.T) {
	setup(t)
	connectSeed(t)
	twoInserts := writeSQL(t, "two.sql", "INSERT INTO users VALUES (3, 'carol');\nINSERT INTO users VALUES (4, 'dave');\n")
	empty := writeSQL(t, "empty.sql", "  \n-- nothing\n")

	runSteps(t, []step{
		{
			name:     "exec-inline",
			args:     []string{"exec", "INSERT INTO users VALUES (10, 'zoe')"},
			wantOut:  "affected:1\n",
			wantCode: 0,
		},
		{
			// exec joins argv with spaces, so an unquoted statement still reaches the server.
			name:     "exec-argv-join",
			args:     []string{"exec", "INSERT", "INTO", "users", "VALUES", "(11,", "'yan')"},
			wantOut:  "affected:1\n",
			wantCode: 0,
		},
		{
			// Both statements run; the count is the last one's, which is the inline contract today.
			name:     "exec-inline-two-statements",
			args:     []string{"exec", "INSERT INTO users VALUES (12, 'x'); INSERT INTO users VALUES (13, 'w')"},
			wantOut:  "affected:1\n",
			wantCode: 0,
		},
		{
			name:     "exec-no-match",
			args:     []string{"exec", "UPDATE users SET name = name WHERE id < 0"},
			wantOut:  "affected:0\n",
			wantCode: 0,
		},
		{
			name:     "exec-file-sums",
			args:     []string{"exec-file", twoInserts},
			wantOut:  "affected:2\n",
			wantCode: 0,
		},
		{
			// --file alone is a complete invocation: no positional argument is required.
			name:     "exec-file-flag-sums",
			args:     []string{"exec", "--file", writeSQL(t, "flag.sql", "INSERT INTO users VALUES (5, 'eve');\nINSERT INTO users VALUES (6, 'frank');\n")},
			wantOut:  "affected:2\n",
			wantCode: 0,
		},
		{
			name:     "exec-no-input",
			args:     []string{"exec"},
			wantErr:  "error:usage|requires SQL or --file\n",
			wantCode: 2,
		},
		{
			name:     "exec-empty-input",
			args:     []string{"exec", "--file", empty},
			wantErr:  "error:usage|empty SQL input\n",
			wantCode: 2,
		},
		{
			// The conflict is refused before any statement runs.
			name:     "exec-conflict",
			args:     []string{"exec", "--file", empty, "INSERT INTO users VALUES (99, 'bad')"},
			wantErr:  "error:usage|--file and SQL arguments are exclusive\n",
			wantCode: 2,
		},
		{
			// csv keeps its header on an empty set, so this proves the refused write left no row.
			name:     "exec-conflict-wrote-nothing",
			args:     []string{"q", "SELECT id FROM users WHERE id = 99"},
			wantOut:  "id\n",
			wantCode: 0,
		},
		{
			name:     "schema-seeded",
			args:     []string{"schema"},
			wantOut:  "users(id:INTEGER PK, name:TEXT)\n",
			wantCode: 0,
		},
		{
			name:     "schema-one",
			args:     []string{"schema", "users"},
			wantOut:  "users(id:INTEGER PK, name:TEXT)\n",
			wantCode: 0,
		},
		{
			// use takes an alias only: a URL is an unknown alias, not a connection attempt.
			name:     "use-url",
			args:     []string{"use", "mysql://localhost/db"},
			wantErr:  "error:not_found|connection 'mysql://localhost/db' not found\n",
			wantCode: 4,
		},
	})
}

// TestExecFileParity pins `exec --file` to `exec-file`: same file, same output, same count.
func TestExecFileParity(t *testing.T) {
	setup(t)
	connectSeed(t)
	two := writeSQL(t, "parity.sql", "UPDATE users SET name = name WHERE id = 1;\nUPDATE users SET name = name WHERE id = 2;\n")
	wantOut, wantErr, wantCode := run(t, "exec-file", two)
	stdout, stderr, code := run(t, "exec", "--file", two)
	if stdout != wantOut || stderr != wantErr || code != wantCode {
		t.Errorf("exec --file = (%q, %q, %d), exec-file = (%q, %q, %d)", stdout, stderr, code, wantOut, wantErr, wantCode)
	}
	// A single-statement file and the inline form agree too.
	one := writeSQL(t, "one.sql", "UPDATE users SET name = name WHERE id = 1\n")
	wantOut, wantErr, wantCode = run(t, "exec", "UPDATE users SET name = name WHERE id = 1")
	stdout, stderr, code = run(t, "exec", "--file", one)
	if stdout != wantOut || stderr != wantErr || code != wantCode {
		t.Errorf("exec --file one = (%q, %q, %d), inline = (%q, %q, %d)", stdout, stderr, code, wantOut, wantErr, wantCode)
	}
}

// TestExecFromStdin pins `--file -` to the file form and empty stdin to a usage error.
func TestExecFromStdin(t *testing.T) {
	setup(t)
	connectSeed(t)
	sql := "UPDATE users SET name = name WHERE id = 1;\nUPDATE users SET name = name WHERE id = 2;\n"
	wantOut, wantErr, wantCode := run(t, "exec", "--file", writeSQL(t, "stdin.sql", sql))
	stdout, stderr, code := runIn(t, sql, "exec", "--file", "-")
	if stdout != wantOut || stderr != wantErr || code != wantCode {
		t.Errorf("--file - = (%q, %q, %d), file = (%q, %q, %d)", stdout, stderr, code, wantOut, wantErr, wantCode)
	}
	stdout, stderr, code = runIn(t, "", "exec", "--file", "-")
	if stdout != "" || stderr != "error:usage|empty SQL input\n" || code != 2 {
		t.Errorf("empty stdin = (%q, %q, %d), want a usage error", stdout, stderr, code)
	}
}

// TestExecFileStopsAtFailure pins that a failure prints no summary, keeps the earlier
// statements applied, runs nothing after it, and never echoes the statement body.
func TestExecFileStopsAtFailure(t *testing.T) {
	setup(t)
	connectSeed(t)
	sql := "INSERT INTO users VALUES (20, 'ok-row');\n" +
		"INSERT INTO users VALUES (1, 'sekret-marker', 'too-many');\n" +
		"INSERT INTO users VALUES (21, 'never-row');\n"
	stdout, stderr, code := run(t, "exec", "--file", writeSQL(t, "bad.sql", sql))
	if stdout != "" {
		t.Errorf("stdout = %q, want no summary on failure", stdout)
	}
	if code != 12 {
		t.Errorf("exit code = %d, want 12 (sql_error) from %q", code, stderr)
	}
	if !strings.HasPrefix(stderr, "error:sql_error|") {
		t.Errorf("stderr = %q, want a sql_error", stderr)
	}
	if strings.Contains(stderr, "sekret-marker") {
		t.Errorf("stderr = %q, want it to hide the statement body", stderr)
	}
	if stdout, _, _ := run(t, "q", "SELECT id FROM users WHERE id IN (20, 21)"); stdout != "id\n20\n" {
		t.Errorf("rows = %q, want only the statement before the failure applied", stdout)
	}
}
