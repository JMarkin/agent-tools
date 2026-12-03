package cli_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// analyticsFixture is one small database with an FK, an index, mixed types, a NULL,
// a low-cardinality text column, high-cardinality columns and an empty table.
var analyticsFixture = []string{
	"CREATE TABLE users(id INTEGER PRIMARY KEY, email TEXT NOT NULL, age INTEGER, score REAL, active BOOLEAN, created TEXT)",
	"CREATE TABLE orders(id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id), total REAL, status TEXT)",
	"CREATE INDEX idx_orders_user ON orders(user_id)",
	"CREATE TABLE metrics(id INTEGER PRIMARY KEY, value REAL, label TEXT)",
	"CREATE TABLE empty_log(id INTEGER PRIMARY KEY)",
	"INSERT INTO users VALUES (1, 'alice@example.com', 30, 9.5, 1, '2024-01-02')",
	"INSERT INTO users VALUES (2, 'bob@example.com', 25, 7.25, 0, '2024-02-03')",
	"INSERT INTO users VALUES (3, 'carol@example.com', NULL, 8.0, 1, NULL)",
	"INSERT INTO orders VALUES (1, 1, 20.0, 'paid')",
	"INSERT INTO orders VALUES (2, 1, 5.5, 'paid')",
	"INSERT INTO orders VALUES (3, 2, 12.25, 'new')",
	"WITH RECURSIVE c(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM c WHERE n<25) " +
		"INSERT INTO metrics(id, value, label) SELECT n, n*1.5, 'label-' || n FROM c",
}

// diffExtra makes the diff target differ by one column and one table.
var diffExtra = []string{
	"ALTER TABLE users ADD COLUMN phone TEXT",
	"CREATE TABLE sessions(id INTEGER PRIMARY KEY, token TEXT)",
}

// auditFixture holds one case per audit finding: no index, empty, phantom FK, no PK.
var auditFixture = []string{
	"CREATE TABLE users(id INTEGER PRIMARY KEY, email TEXT)",
	"CREATE TABLE empty_table(x INTEGER PRIMARY KEY)",
	"CREATE TABLE big(id INTEGER PRIMARY KEY, value TEXT)",
	"CREATE TABLE logs(id INTEGER PRIMARY KEY, msg TEXT, user_id INTEGER)",
	"CREATE TABLE notes(body TEXT)",
	"INSERT INTO users VALUES (1, 'alice@example.com')",
	"INSERT INTO logs VALUES (1, 'signin', 1)",
	"INSERT INTO logs VALUES (2, 'signout', 1)",
	"INSERT INTO notes VALUES ('hello')",
	"WITH RECURSIVE c(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM c WHERE n<1500) " +
		"INSERT INTO big(id, value) SELECT n, 'v' FROM c",
}

// seedDB builds name inside the test cwd and returns its URL.
func seedDB(t *testing.T, name string, statements []string) string {
	t.Helper()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	db, err := sql.Open("sqlite", filepath.Join(cwd, name))
	if err != nil {
		t.Fatalf("open %s: %v", name, err)
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("seed %q: %v", statement, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close %s: %v", name, err)
	}
	return sqliteURL(t, name)
}

func appendFixture(statements ...string) []string {
	return append(append([]string{}, analyticsFixture...), statements...)
}

func TestProfile(t *testing.T) {
	setup(t)
	t.Setenv("JMDB_URL", seedDB(t, "analytics.db", analyticsFixture))

	runSteps(t, []step{
		{
			name: "users",
			args: []string{"profile", "users"},
			wantOut: `rows:3
id:INTEGER distinct=3 values=[1=1,2=1,3=1]
email:TEXT distinct=3 values=[carol@example.com=1,bob@example.com=1,alice@example.com=1]
age:INTEGER distinct=2 nulls=1 values=[30=1,25=1]
score:REAL distinct=3 values=[9.5=1,8.0=1,7.25=1]
active:BOOLEAN distinct=2 values=[1=2,0=1]
created:TEXT distinct=2 nulls=1 values=[2024-02-03=1,2024-01-02=1]
`,
		},
		{
			name: "high-cardinality",
			args: []string{"profile", "metrics"},
			wantOut: `rows:25
id:INTEGER distinct=25 min=1 max=25 avg=13.0
value:REAL distinct=25 min=1.5 max=37.5 avg=19.5
label:TEXT distinct=25 sample=[label-1,label-2,label-3]
`,
		},
		{name: "empty-table", args: []string{"profile", "empty_log"}, wantOut: "rows:0\n"},
		{
			name:            "unknown-table",
			args:            []string{"profile", "nosuch"},
			wantErrContains: "error:not_found|",
			wantCode:        4,
		},
	})
}

func TestSnap(t *testing.T) {
	setup(t)
	t.Setenv("JMDB_URL", seedDB(t, "analytics.db", analyticsFixture))

	runSteps(t, []step{{
		name: "snap",
		args: []string{"snap"},
		wantOut: `empty_log(id:INTEGER PK) [0]
metrics(id:INTEGER PK, value:REAL, label:TEXT) [25]
  value:REAL distinct=25 min=1.5 max=37.5 avg=19.5
  label:TEXT distinct=25 sample=[label-1,label-2,label-3]
orders(id:INTEGER PK, user_id:INTEGER FK->users.id, total:REAL, status:TEXT) [3]
  user_id:INTEGER distinct=2 values=[1=2,2=1]
  total:REAL distinct=3 values=[20.0=1,12.25=1,5.5=1]
  status:TEXT distinct=2 values=[paid=2,new=1]
users(id:INTEGER PK, email:TEXT, age:INTEGER, score:REAL, active:BOOLEAN, created:TEXT) [3]
  email:TEXT distinct=3 values=[carol@example.com=1,bob@example.com=1,alice@example.com=1]
  age:INTEGER distinct=2 nulls=1 values=[30=1,25=1]
  score:REAL distinct=3 values=[9.5=1,8.0=1,7.25=1]
  active:BOOLEAN distinct=2 values=[1=2,0=1]
  created:TEXT distinct=2 nulls=1 values=[2024-02-03=1,2024-01-02=1]
---
users -< orders.user_id
`,
	}})
}

func TestERD(t *testing.T) {
	setup(t)
	t.Setenv("JMDB_URL", seedDB(t, "analytics.db", analyticsFixture))

	runSteps(t, []step{{
		name: "erd",
		args: []string{"erd"},
		wantOut: `empty_log(id) [0]
metrics(id, value, label) [25]
orders(id, user_id, total, status) [3]
users(id, email, age, score, active, created) [3]
---
users -< orders.user_id
`,
	}})
}

func TestAudit(t *testing.T) {
	setup(t)
	t.Setenv("JMDB_URL", seedDB(t, "audit.db", auditFixture))

	runSteps(t, []step{
		{
			name: "findings",
			args: []string{"audit"},
			wantOut: `no_index:big(1500 rows)
empty:empty_table
phantom_fk:logs.user_id->users
no_pk:notes
`,
		},
		{
			name:    "connections-1",
			args:    []string{"audit", "--connections", "1"},
			wantOut: "no_index:big(1500 rows)\nempty:empty_table\nphantom_fk:logs.user_id->users\nno_pk:notes\n",
		},
		{
			name:    "connections-32",
			args:    []string{"audit", "--connections", "32"},
			wantOut: "no_index:big(1500 rows)\nempty:empty_table\nphantom_fk:logs.user_id->users\nno_pk:notes\n",
		},
		{
			name:            "not-a-number",
			args:            []string{"audit", "--connections", "many"},
			wantErrContains: "error:usage|invalid argument \"many\" for \"--connections\" flag",
			wantCode:        2,
		},
	})
}

func TestAuditClean(t *testing.T) {
	setup(t)
	t.Setenv("JMDB_URL", seedDB(t, "clean.db", []string{
		"CREATE TABLE users(id INTEGER PRIMARY KEY, email TEXT)",
		"CREATE INDEX idx_users_email ON users(email)",
		"INSERT INTO users VALUES (1, 'alice@example.com')",
	}))

	runSteps(t, []step{{
		name:    "no-findings",
		args:    []string{"audit"},
		wantOut: "ok:no issues found\n",
	}})
}

// TestAuditQuotedTable pins that a table name with an embedded quote is counted, not
// refused (AC-07); 1500 rows is the audit threshold that prints the count.
func TestAuditQuotedTable(t *testing.T) {
	setup(t)
	t.Setenv("JMDB_URL", seedDB(t, "quoted.db", []string{
		`CREATE TABLE "has""quote"(x INTEGER)`,
		"WITH RECURSIVE c(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM c WHERE n<1500) " +
			`INSERT INTO "has""quote" SELECT n FROM c`,
	}))

	runSteps(t, []step{{
		name:    "counted",
		args:    []string{"audit"},
		wantOut: "no_pk:has\"quote\nno_index:has\"quote(1500 rows)\n",
	}})
}

func TestDiff(t *testing.T) {
	setup(t)
	fromURL := seedDB(t, "a.db", analyticsFixture)
	toURL := seedDB(t, "b.db", appendFixture(diffExtra...))
	// c changes one column type, the only change line shape left uncovered.
	typeURL := seedDB(t, "c.db", append([]string{
		strings.Replace(analyticsFixture[0], "id INTEGER", "id INT", 1),
	}, analyticsFixture[1:]...))

	for _, conn := range []struct{ alias, url string }{
		{"a", fromURL}, {"b", toURL}, {"c", typeURL},
	} {
		if _, stderr, code := run(t, "connect", conn.url, "--as", conn.alias); code != 0 {
			t.Fatalf("connect %s: code %d, stderr %q", conn.alias, code, stderr)
		}
	}

	runSteps(t, []step{
		{
			name:    "added-column-and-table",
			args:    []string{"diff", "--from", "a", "--to", "b"},
			wantOut: "+sessions(id:INTEGER PK, token:TEXT)\n~users: +phone:TEXT\n",
		},
		{
			name:    "reverse",
			args:    []string{"diff", "--from", "b", "--to", "a"},
			wantOut: "-sessions(id:INTEGER PK, token:TEXT)\n~users: -phone\n",
		},
		{
			name:    "changed-type",
			args:    []string{"diff", "--from", "a", "--to", "c"},
			wantOut: "~users: ~id:INTEGERPK->INTPK\n",
		},
		{
			name:    "identical",
			args:    []string{"diff", "--from", "a", "--to", "a"},
			wantOut: "ok:schemas are identical\n",
		},
		{
			name:     "unknown-to",
			args:     []string{"diff", "--from", "a", "--to", "zzz"},
			wantErr:  "error:not_found|connection 'zzz' not found\n",
			wantCode: 4,
		},
		{
			name:     "unknown-from",
			args:     []string{"diff", "--from", "zzz", "--to", "a"},
			wantErr:  "error:not_found|connection 'zzz' not found\n",
			wantCode: 4,
		},
		{
			name:     "missing-from",
			args:     []string{"diff", "--to", "a"},
			wantErr:  "error:usage|required flag(s) \"from\" not set\n",
			wantCode: 2,
		},
		{
			name:     "missing-to",
			args:     []string{"diff", "--from", "a"},
			wantErr:  "error:usage|required flag(s) \"to\" not set\n",
			wantCode: 2,
		},
	})
}

// TestProfileDateColumn pins modernc's DATE handling: it yields time.Time, so a date prints
// as a date once the midnight time part is dropped.
func TestProfileDateColumn(t *testing.T) {
	setup(t)
	t.Setenv("JMDB_URL", seedDB(t, "dates.db", []string{
		"CREATE TABLE stamps(id INTEGER PRIMARY KEY, created DATE)",
		"INSERT INTO stamps VALUES (1, '2024-01-02')",
	}))

	runSteps(t, []step{{
		name: "date",
		args: []string{"profile", "stamps"},
		wantOut: `rows:1
id:INTEGER distinct=1 values=[1=1]
created:DATE distinct=1 values=[2024-01-02=1]
`,
	}})
}
