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
