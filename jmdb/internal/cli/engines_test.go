package cli_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// engineURL reads the stage 5 CI connection string; empty means skip, so no
// credentials or hosts are hardcoded here.
func engineURL(t *testing.T, env string) string {
	t.Helper()
	url := os.Getenv(env)
	if url == "" {
		t.Skip(env + " not set")
	}
	return url
}

// uniqueTable keeps parallel runs and leftovers from earlier runs apart.
func uniqueTable(prefix string) string {
	return prefix + strconv.FormatInt(time.Now().UnixNano(), 36)
}

func TestCLIPostgres(t *testing.T) {
	url := engineURL(t, "JMDB_TEST_PG_URL")
	setup(t)
	t.Setenv("JMDB_URL", url)

	users, orders := uniqueTable("jmdb_cli_users_"), uniqueTable("jmdb_cli_orders_")
	t.Cleanup(func() {
		for _, table := range []string{orders, users} {
			run(t, "exec", "DROP TABLE IF EXISTS \""+table+"\" CASCADE")
		}
	})

	runSteps(t, []step{
		{
			name:    "create-users",
			args:    []string{"exec", "CREATE TABLE " + users + " (id integer PRIMARY KEY, name text, created timestamp)"},
			wantOut: "affected:0\n",
		},
		{
			name:    "create-orders",
			args:    []string{"exec", "CREATE TABLE " + orders + " (id integer PRIMARY KEY, user_id integer REFERENCES " + users + "(id), amount numeric(10, 2))"},
			wantOut: "affected:0\n",
		},
		{
			name:    "insert",
			args:    []string{"exec", "INSERT INTO " + users + " (id, name, created) VALUES (1, 'alice', '2024-01-02 03:04:05'), (2, 'bob', NULL)"},
			wantOut: "affected:2\n",
		},
		{name: "tables", args: []string{"tables"}, wantOutContains: users},
		{name: "schema", args: []string{"schema", users}, wantOutContains: "created:TIMESTAMP"},
		{name: "q", args: []string{"q", "SELECT id, name FROM " + users + " ORDER BY id"}, wantOutContains: "1,alice"},
		{name: "sample", args: []string{"sample", users, "1"}, wantOutContains: "id,name,created"},
		{name: "count", args: []string{"count", users}, wantOut: "2\n"},
		{name: "explain", args: []string{"explain", "SELECT * FROM " + users}, wantOutContains: users},
		{name: "snap", args: []string{"snap"}, wantOutContains: users + "(id:INTEGER PK"},
		{name: "erd", args: []string{"erd"}, wantOutContains: users + " -< " + orders + ".user_id"},
	})
}

func TestCLIClickHouse(t *testing.T) {
	url := engineURL(t, "JMDB_TEST_CH_URL")
	setup(t)
	t.Setenv("JMDB_URL", url)

	table := uniqueTable("jmdb_cli_events_")
	t.Cleanup(func() {
		run(t, "exec", "DROP TABLE IF EXISTS \""+table+"\"")
	})

	runSteps(t, []step{
		{
			name:    "create",
			args:    []string{"exec", "CREATE TABLE " + table + " (id UInt64, name String) ENGINE = MergeTree ORDER BY id"},
			wantOut: "affected:0\n",
		},
		{
			name:    "insert",
			args:    []string{"exec", "INSERT INTO " + table + " (id, name) VALUES (1, 'alice'), (2, 'bob')"},
			wantOut: "affected:0\n",
		},
		{name: "tables", args: []string{"tables"}, wantOutContains: table},
		{name: "schema", args: []string{"schema", table}, wantOutContains: "id:UInt64"},
		{name: "q", args: []string{"q", "SELECT id, name FROM " + table + " ORDER BY id"}, wantOutContains: "1,alice"},
		{name: "sample", args: []string{"sample", table, "1"}, wantOutContains: "id,name"},
		{name: "count", args: []string{"count", table}, wantOut: "2\n"},
		{name: "explain", args: []string{"explain", "SELECT * FROM " + table}, wantOutContains: "ReadFromMergeTree"},
		{name: "snap", args: []string{"snap"}, wantOutContains: table + "(id:UInt64 PK"},
		{name: "erd", args: []string{"erd"}, wantOutContains: table + "(id, name)"},
	})
}

// sqliteSeedEnv is the variable naming the compose-seeded shop database.
const sqliteSeedEnv = "JMDB_TEST_SQLITE_PATH"

// TestCLISQLite reads the seeded shop file, the same data the other two engines hold.
func TestCLISQLite(t *testing.T) {
	path := engineURL(t, sqliteSeedEnv)
	setup(t)
	t.Setenv("JMDB_URL", "sqlite://"+filepath.ToSlash(path))

	runSteps(t, []step{
		{name: "tables", args: []string{"tables"}, wantOut: "orders\nusers\n"},
		{
			name:    "schema",
			args:    []string{"schema", "users"},
			wantOut: "users(id:INTEGER PK, name:TEXT, email:TEXT, role:TEXT, phone:TEXT)\n",
		},
		{name: "describe", args: []string{"describe", "orders"}, wantOut: "rows:5\nfk:user_id->users.id\n"},
		{name: "indexes", args: []string{"indexes", "users"}, wantOut: "idx_users_role(role)\nidx_users_email(UNIQUE email)\n"},
		{name: "fks", args: []string{"fks", "orders"}, wantOut: "user_id->users.id\n"},
		{name: "count", args: []string{"count", "users"}, wantOut: "4\n"},
		{
			name:    "q",
			args:    []string{"q", "SELECT name FROM users ORDER BY id"},
			wantOut: "name\nAlice\nBob\nCharlie\nDana\n",
		},
		{name: "sample", args: []string{"sample", "orders", "5"}, wantOutContains: "id,user_id,amount,status,created_at"},
		{
			name:            "snap",
			args:            []string{"snap"},
			wantOutContains: "users(id:INTEGER PK, name:TEXT, email:TEXT, role:TEXT, phone:TEXT) [4]",
		},
		{name: "erd", args: []string{"erd"}, wantOutContains: "---\nusers -< orders.user_id\n"},
	})
}

// connectAlias saves url under alias with extra flags; a failure invalidates the run.
func connectAlias(t *testing.T, url, alias string, extra ...string) {
	t.Helper()
	args := append([]string{"connect", url, "--as", alias}, extra...)
	if _, stderr, code := run(t, args...); code != 0 {
		t.Fatalf("%v: exit %d, stderr %q", args, code, stderr)
	}
}

// readCase is one command of the contract's read surface (cli-output.md §4) plus what
// this engine may not answer.
type readCase struct {
	args       []string
	mayBeEmpty bool // the engine has no such metadata: exit 0, but nothing printed
	randomRows bool // sample draws random rows, so only the header is comparable
}

// readSurface runs the reads on the active alias and returns one stdout per case.
func readSurface(t *testing.T, alias string, cases []readCase) []string {
	t.Helper()
	if _, stderr, code := run(t, "use", alias); code != 0 {
		t.Fatalf("use %s: exit %d, stderr %q", alias, code, stderr)
	}
	outputs := make([]string, len(cases))
	for i, c := range cases {
		stdout, stderr, code := run(t, c.args...)
		if code != 0 {
			t.Fatalf("[%s] %v: exit %d, stderr %q", alias, c.args, code, stderr)
		}
		outputs[i] = stdout
	}
	return outputs
}

// readParity asserts the protected alias answers each read exactly as its writable twin
// does (FR-007), and that a read the engine can answer is never empty.
func readParity(t *testing.T, cases []readCase) {
	t.Helper()
	writable := readSurface(t, "rw", cases)
	protected := readSurface(t, "ro", cases)
	// Without this the comparison would pass on two writable aliases.
	if stdout, stderr, code := run(t, "status"); code != 0 || !strings.Contains(stdout, "|readonly") {
		t.Fatalf("status = %q (exit %d, stderr %q), want the protection reported", stdout, code, stderr)
	}
	for i, c := range cases {
		got, want := protected[i], writable[i]
		if !c.mayBeEmpty && strings.TrimSpace(want) == "" {
			t.Errorf("%v: writable alias printed nothing, want output", c.args)
		}
		if c.randomRows {
			got, want = firstLine(got), firstLine(want)
		}
		if got != want {
			t.Errorf("%v: read-only printed %q, writable printed %q", c.args, got, want)
		}
	}
}

// firstLine is all a random sample keeps identical between two runs.
func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return line
}

// TestCLIReadOnlyParitySQLite reads the seeded shop file through a protected alias and
// through a writable one: every read of cli-output.md §4 must agree (FR-007).
func TestCLIReadOnlyParitySQLite(t *testing.T) {
	url := "sqlite://" + filepath.ToSlash(engineURL(t, sqliteSeedEnv))
	setup(t)
	connectAlias(t, url, "rw")
	connectAlias(t, url, "ro", "--readonly")

	readParity(t, []readCase{
		{args: []string{"tables"}},
		{args: []string{"schema", "users"}},
		{args: []string{"describe", "orders"}},
		{args: []string{"indexes", "users"}},
		{args: []string{"fks", "orders"}},
		{args: []string{"count", "users"}},
		{args: []string{"sample", "orders", "2"}, randomRows: true},
		{args: []string{"explain", "SELECT id, name FROM users ORDER BY id"}},
		{args: []string{"q", "SELECT id, name FROM users ORDER BY id", "-f", "json"}},
	})
}

// TestCLIReadOnlyParityPostgres seeds two related tables, then compares every read on a
// protected alias with the same read on a writable one (FR-007, FR-013).
func TestCLIReadOnlyParityPostgres(t *testing.T) {
	url := engineURL(t, "JMDB_TEST_PG_URL")
	setup(t)
	users, orders := uniqueTable("jmdb_par_users_"), uniqueTable("jmdb_par_orders_")
	index := uniqueTable("jmdb_par_idx_")
	connectAlias(t, url, "rw")
	t.Cleanup(func() {
		run(t, "use", "rw")
		for _, table := range []string{orders, users} {
			run(t, "exec", "DROP TABLE IF EXISTS \""+table+"\" CASCADE")
		}
	})

	runSteps(t, []step{
		{
			name:    "create-users",
			args:    []string{"exec", "CREATE TABLE " + users + " (id integer PRIMARY KEY, name text)"},
			wantOut: "affected:0\n",
		},
		{
			name:    "create-index",
			args:    []string{"exec", "CREATE INDEX " + index + " ON " + users + " (name)"},
			wantOut: "affected:0\n",
		},
		{
			name:    "create-orders",
			args:    []string{"exec", "CREATE TABLE " + orders + " (id integer PRIMARY KEY, user_id integer REFERENCES " + users + "(id))"},
			wantOut: "affected:0\n",
		},
		{
			name:    "insert",
			args:    []string{"exec", "INSERT INTO " + users + " (id, name) VALUES (1, 'alice'), (2, 'bob')"},
			wantOut: "affected:2\n",
		},
	})
	connectAlias(t, url, "ro", "--readonly")

	readParity(t, []readCase{
		{args: []string{"tables"}},
		{args: []string{"schema", users}},
		{args: []string{"describe", users}},
		{args: []string{"indexes", users}},
		{args: []string{"fks", orders}},
		{args: []string{"count", users}},
		{args: []string{"sample", users, "2"}, randomRows: true},
		{args: []string{"explain", "SELECT id, name FROM " + users + " ORDER BY id"}},
		{args: []string{"q", "SELECT id, name FROM " + users + " ORDER BY id", "-f", "json"}},
	})
}

// TestCLIReadOnlyParityClickHouse seeds one table with a skipping index, then compares
// every read on a protected alias with the same read on a writable one (FR-007).
func TestCLIReadOnlyParityClickHouse(t *testing.T) {
	url := engineURL(t, "JMDB_TEST_CH_URL")
	setup(t)
	table := uniqueTable("jmdb_par_events_")
	connectAlias(t, url, "rw")
	t.Cleanup(func() {
		run(t, "use", "rw")
		run(t, "exec", "DROP TABLE IF EXISTS \""+table+"\"")
	})

	runSteps(t, []step{
		{
			name:    "create",
			args:    []string{"exec", "CREATE TABLE " + table + " (id UInt64, name String, INDEX idx_name name TYPE bloom_filter GRANULARITY 1) ENGINE = MergeTree ORDER BY id"},
			wantOut: "affected:0\n",
		},
		{
			name:    "insert",
			args:    []string{"exec", "INSERT INTO " + table + " (id, name) VALUES (1, 'alice'), (2, 'bob')"},
			wantOut: "affected:0\n",
		},
	})
	connectAlias(t, url, "ro", "--readonly")

	readParity(t, []readCase{
		{args: []string{"tables"}},
		{args: []string{"schema", table}},
		{args: []string{"describe", table}},
		{args: []string{"indexes", table}},
		{args: []string{"fks", table}, mayBeEmpty: true}, // ClickHouse has no foreign keys
		{args: []string{"count", table}},
		{args: []string{"sample", table, "2"}, randomRows: true},
		{args: []string{"explain", "SELECT id, name FROM " + table + " ORDER BY id"}},
		{args: []string{"q", "SELECT id, name FROM " + table + " ORDER BY id", "-f", "json"}},
	})
}

// TestCLIClickHouseHTTPPort proves the CLI surfaces the native-protocol error.
func TestCLIClickHouseHTTPPort(t *testing.T) {
	setup(t)
	_, stderr, code := run(t, "connect", "clickhouse://localhost:8123/default")
	if code == 0 {
		t.Fatal("connect on port 8123 succeeded, want an error")
	}
	if !strings.Contains(stderr, "port 8123 is HTTP") {
		t.Errorf("stderr = %q, want it to explain the HTTP port", stderr)
	}
}
