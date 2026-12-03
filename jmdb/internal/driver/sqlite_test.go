package driver_test

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"

	_ "modernc.org/sqlite"
)

func createDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = db.Close() }()

	for _, stmt := range []string{
		`CREATE TABLE users(id INTEGER PRIMARY KEY, name TEXT NOT NULL, created TIMESTAMP)`,
		`CREATE TABLE orders(id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id), amount REAL)`,
		`CREATE INDEX idx_orders_user ON orders(user_id)`,
		`CREATE UNIQUE INDEX idx_users_name ON users(name)`,
		`INSERT INTO users(id, name, created) VALUES (1, 'alice', '2024-01-02 03:04:05')`,
		`INSERT INTO users(id, name) VALUES (2, 'bob')`,
		`INSERT INTO orders(id, user_id, amount) VALUES (1, 1, 9.5)`,
		`INSERT INTO orders(id, user_id, amount) VALUES (2, 2, 1.0)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
	return path
}

func openDriver(t *testing.T) driver.Driver {
	t.Helper()
	// The prefix form this CLI accepts is sqlite:// plus an absolute path.
	d, err := driver.Open("sqlite://"+createDB(t), driver.Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return d
}

func TestSQLiteQuotedIdentifiers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "q.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = db.Close() }()
	// Identifiers with an embedded quote must not break catalog or sample queries.
	if _, err := db.Exec(`CREATE TABLE "a""b"("c""d" INTEGER PRIMARY KEY, x TEXT)`); err != nil {
		t.Fatalf("exec: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO "a""b" VALUES (1, 'v')`); err != nil {
		t.Fatalf("exec: %v", err)
	}

	d, err := driver.Open("sqlite://"+path, driver.Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = d.Close() }()

	tables, err := d.Tables()
	if err != nil || !reflect.DeepEqual(tables, []string{`a"b`}) {
		t.Fatalf("Tables() = %v, %v", tables, err)
	}
	columns, err := d.Columns(`a"b`)
	if err != nil || len(columns) != 2 || columns[0].Name != `c"d` || !columns[0].IsPK {
		t.Fatalf("Columns() = %v, %v", columns, err)
	}
	if _, _, err := d.Sample(`a"b`, 1); err != nil {
		t.Fatalf("Sample: %v", err)
	}
	if _, err := d.Indexes(`a"b`); err != nil {
		t.Fatalf("Indexes: %v", err)
	}
	if _, err := d.ForeignKeys(`a"b`); err != nil {
		t.Fatalf("ForeignKeys: %v", err)
	}
}

// TestSQLiteRowCount pins that a table name is quoted by the driver, not by the caller.
func TestSQLiteRowCount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "count.db")
	handle, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = handle.Close() }()

	for _, table := range []struct {
		name string
		rows int
	}{
		{"plain", 2},
		{"has space", 3},
		{"select", 1},
		{`has"quote`, 4},
	} {
		create := "CREATE TABLE " + quoteIdent(table.name) + "(id INTEGER PRIMARY KEY)"
		if _, err := handle.Exec(create); err != nil {
			t.Fatalf("create %q: %v", table.name, err)
		}
		for i := range table.rows {
			insert := fmt.Sprintf("INSERT INTO %s VALUES (%d)", quoteIdent(table.name), i+1)
			if _, err := handle.Exec(insert); err != nil {
				t.Fatalf("insert into %q: %v", table.name, err)
			}
		}
	}

	d, err := driver.Open("sqlite://"+path, driver.Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = d.Close() }()

	for _, table := range []struct {
		name string
		rows int
	}{
		{"plain", 2},
		{"has space", 3},
		{"select", 1},
		{`has"quote`, 4},
	} {
		got, err := d.RowCount(table.name)
		if err != nil {
			t.Errorf("RowCount(%q): %v", table.name, err)
			continue
		}
		if got != int64(table.rows) {
			t.Errorf("RowCount(%q) = %d, want %d", table.name, got, table.rows)
		}
	}
}

// quoteIdent is the SQL spelling the test fixture itself needs; the driver under
// test owns its own quoting.
func quoteIdent(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

func TestSQLiteMetadata(t *testing.T) {
	d := openDriver(t)

	if got := d.Name(); got != "sqlite" {
		t.Errorf("Name() = %q", got)
	}

	tables, err := d.Tables()
	if err != nil {
		t.Fatalf("Tables: %v", err)
	}
	if want := []string{"orders", "users"}; !reflect.DeepEqual(tables, want) {
		t.Errorf("Tables() = %v, want %v", tables, want)
	}

	columns, err := d.Columns("orders")
	if err != nil {
		t.Fatalf("Columns: %v", err)
	}
	wantColumns := []driver.ColumnInfo{
		{Name: "id", Type: "INTEGER", IsPK: true},
		{Name: "user_id", Type: "INTEGER", FK: "users.id"},
		{Name: "amount", Type: "REAL"},
	}
	if !reflect.DeepEqual(columns, wantColumns) {
		t.Errorf("Columns(orders) = %+v, want %+v", columns, wantColumns)
	}

	indexes, err := d.Indexes("orders")
	if err != nil {
		t.Fatalf("Indexes(orders): %v", err)
	}
	if len(indexes) != 1 || indexes[0].Name != "idx_orders_user" ||
		!reflect.DeepEqual(indexes[0].Columns, []string{"user_id"}) || indexes[0].Unique {
		t.Errorf("Indexes(orders) = %+v", indexes)
	}
	if got := indexes[0].String(); got != "idx_orders_user(user_id)" {
		t.Errorf("Indexes(orders)[0].String() = %q", got)
	}

	userIndexes, err := d.Indexes("users")
	if err != nil {
		t.Fatalf("Indexes(users): %v", err)
	}
	if len(userIndexes) != 1 || !userIndexes[0].Unique {
		t.Fatalf("Indexes(users) = %+v", userIndexes)
	}
	if got := userIndexes[0].String(); got != "idx_users_name(UNIQUE name)" {
		t.Errorf("Indexes(users)[0].String() = %q", got)
	}

	fks, err := d.ForeignKeys("orders")
	if err != nil {
		t.Fatalf("ForeignKeys: %v", err)
	}
	wantFKs := []driver.FKInfo{{Column: "user_id", RefTable: "users", RefColumn: "id"}}
	if !reflect.DeepEqual(fks, wantFKs) {
		t.Errorf("ForeignKeys(orders) = %+v, want %+v", fks, wantFKs)
	}
	if got := fks[0].String(); got != "user_id->users.id" {
		t.Errorf("ForeignKeys(orders)[0].String() = %q", got)
	}
}

func TestSQLiteData(t *testing.T) {
	d := openDriver(t)

	count, err := d.RowCount("users")
	if err != nil {
		t.Fatalf("RowCount: %v", err)
	}
	if count != 2 {
		t.Errorf("RowCount(users) = %d, want 2", count)
	}

	columns, rows, err := d.Query("SELECT id, name, created FROM users ORDER BY id")
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if want := []string{"id", "name", "created"}; !reflect.DeepEqual(columns, want) {
		t.Errorf("Query columns = %v, want %v", columns, want)
	}
	if len(rows) != 2 {
		t.Fatalf("Query returned %d rows, want 2", len(rows))
	}
	if got := rows[0][:2]; !reflect.DeepEqual(got, []any{int64(1), "alice"}) {
		t.Errorf("row 0 = %v", rows[0])
	}
	if _, ok := rows[0][2].(time.Time); !ok {
		t.Errorf("timestamp column = %T, want time.Time", rows[0][2])
	}
	if rows[1][2] != nil {
		t.Errorf("NULL timestamp = %v, want nil", rows[1][2])
	}

	affected, err := d.Exec("UPDATE users SET name = 'zed' WHERE id = 1")
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if affected != 1 {
		t.Errorf("Exec affected = %d, want 1", affected)
	}

	columns, rows, err = d.Sample("orders", 1)
	if err != nil {
		t.Fatalf("Sample: %v", err)
	}
	if want := []string{"id", "user_id", "amount"}; !reflect.DeepEqual(columns, want) {
		t.Errorf("Sample columns = %v, want %v", columns, want)
	}
	if len(rows) != 1 {
		t.Errorf("Sample returned %d rows, want 1", len(rows))
	}

	if _, _, err := d.Query("SELECT * FROM missing"); err == nil {
		t.Error("Query on missing table returned no error")
	}
}

// sqliteSeedPath returns the compose-seeded database; stage 5 CI supplies it, so an
// empty variable means skip rather than a hardcoded path.
func sqliteSeedPath(t *testing.T) string {
	t.Helper()
	path := os.Getenv("JMDB_TEST_SQLITE_PATH")
	if path == "" {
		t.Skip("JMDB_TEST_SQLITE_PATH not set")
	}
	return path
}

// TestSQLiteSeed reads the same shop database the compose postgres holds, so it pins
// the shipped fixture instead of another synthetic schema.
func TestSQLiteSeed(t *testing.T) {
	d, err := driver.Open("sqlite://"+filepath.ToSlash(sqliteSeedPath(t)), driver.Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})

	tables, err := d.Tables()
	if err != nil {
		t.Fatalf("Tables: %v", err)
	}
	if want := []string{"orders", "users"}; !reflect.DeepEqual(tables, want) {
		t.Errorf("Tables() = %v, want %v", tables, want)
	}

	wantColumns := map[string][]driver.ColumnInfo{
		"users": {
			{Name: "id", Type: "INTEGER", IsPK: true},
			{Name: "name", Type: "TEXT"},
			{Name: "email", Type: "TEXT"},
			{Name: "role", Type: "TEXT"},
			{Name: "phone", Type: "TEXT"},
		},
		"orders": {
			{Name: "id", Type: "INTEGER", IsPK: true},
			{Name: "user_id", Type: "INTEGER", FK: "users.id"},
			{Name: "amount", Type: "REAL"},
			{Name: "status", Type: "TEXT"},
			{Name: "created_at", Type: "TEXT"},
		},
	}
	for table, want := range wantColumns {
		columns, err := d.Columns(table)
		if err != nil {
			t.Fatalf("Columns(%s): %v", table, err)
		}
		if !reflect.DeepEqual(columns, want) {
			t.Errorf("Columns(%s) = %+v, want %+v", table, columns, want)
		}
	}

	userIndexes, err := d.Indexes("users")
	if err != nil {
		t.Fatalf("Indexes(users): %v", err)
	}
	wantIndexes := []string{"idx_users_role(role)", "idx_users_email(UNIQUE email)"}
	gotIndexes := make([]string, len(userIndexes))
	for i, index := range userIndexes {
		gotIndexes[i] = index.String()
	}
	if !reflect.DeepEqual(gotIndexes, wantIndexes) {
		t.Errorf("Indexes(users) = %v, want %v", gotIndexes, wantIndexes)
	}

	fks, err := d.ForeignKeys("orders")
	if err != nil {
		t.Fatalf("ForeignKeys(orders): %v", err)
	}
	if len(fks) != 1 || fks[0].String() != "user_id->users.id" {
		t.Errorf("ForeignKeys(orders) = %v, want user_id->users.id", fks)
	}

	for table, want := range map[string]int64{"users": 4, "orders": 5} {
		count, err := d.RowCount(table)
		if err != nil {
			t.Fatalf("RowCount(%s): %v", table, err)
		}
		if count != want {
			t.Errorf("RowCount(%s) = %d, want %d", table, count, want)
		}
	}

	columns, rows, err := d.Query("SELECT name FROM users ORDER BY id")
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if !reflect.DeepEqual(columns, []string{"name"}) {
		t.Errorf("Query columns = %v, want [name]", columns)
	}
	names := make([]string, len(rows))
	for i, row := range rows {
		names[i] = fmt.Sprint(row[0])
	}
	if want := []string{"Alice", "Bob", "Charlie", "Dana"}; !reflect.DeepEqual(names, want) {
		t.Errorf("Query names = %v, want %v", names, want)
	}

	columns, rows, err = d.Sample("orders", 5)
	if err != nil {
		t.Fatalf("Sample: %v", err)
	}
	if len(columns) != 5 || len(rows) != 5 {
		t.Errorf("Sample = %v and %d rows, want 5 columns and 5 rows", columns, len(rows))
	}

	lines, err := d.Explain("SELECT * FROM users")
	if err != nil {
		t.Fatalf("Explain: %v", err)
	}
	if want := []string{"SCAN users"}; !reflect.DeepEqual(lines, want) {
		t.Errorf("Explain = %v, want %v", lines, want)
	}
}

func TestSQLiteExplain(t *testing.T) {
	d := openDriver(t)

	lines, err := d.Explain("SELECT * FROM users")
	if err != nil {
		t.Fatalf("Explain: %v", err)
	}
	if want := []string{"SCAN users"}; !reflect.DeepEqual(lines, want) {
		t.Errorf("Explain = %v, want %v", lines, want)
	}

	// Subquery plans carry a parent id, which is where the two-space indent comes from.
	lines, err = d.Explain("SELECT * FROM users WHERE id IN (SELECT user_id FROM orders)")
	if err != nil {
		t.Fatalf("Explain subquery: %v", err)
	}
	want := []string{
		"SEARCH users USING INTEGER PRIMARY KEY (rowid=?)",
		"LIST SUBQUERY 1",
		"  SCAN orders USING COVERING INDEX idx_orders_user",
	}
	if !reflect.DeepEqual(lines, want) {
		t.Errorf("Explain subquery = %v, want %v", lines, want)
	}
}

func TestDetect(t *testing.T) {
	tests := []struct {
		url  string
		want string
	}{
		{"sqlite:///tmp/app.db", "sqlite"},
		{"/tmp/app.db", "sqlite"},
		{"app.db", "sqlite"},
		{"POSTGRESQL://user@host/db", "postgres"},
		{"postgres://user@host/db", "postgres"},
		{"clickhouse://host:9000/db", "clickhouse"},
		{"mysql://user@host/db", ""},
		{"mariadb://user@host/db", ""},
		{"mssql://host/db", ""},
		{"sqlserver://host/db", ""},
		{"duckdb:///tmp/app.duckdb", ""},
		{"/tmp/app.duckdb", ""},
	}
	for _, tc := range tests {
		if got := driver.Detect(tc.url); got != tc.want {
			t.Errorf("Detect(%q) = %q, want %q", tc.url, got, tc.want)
		}
	}
}

// sqliteReadOnly opens the seeded file through the shipped read-only policy, so the test
// exercises the same DSN the CLI builds.
func sqliteReadOnly(t *testing.T, path string) driver.Driver {
	t.Helper()
	d, err := driver.Open("sqlite://"+filepath.ToSlash(path), driver.Options{ReadOnly: true})
	if err != nil {
		t.Fatalf("Open read-only: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return d
}

// sqliteReadWrite opens the same file without the policy: the only honest witness that a
// refused write left the file alone.
func sqliteReadWrite(t *testing.T, path string) driver.Driver {
	t.Helper()
	d, err := driver.Open("sqlite://"+filepath.ToSlash(path), driver.Options{})
	if err != nil {
		t.Fatalf("Open read-write: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return d
}

// sqliteSnapshot captures the row counts and the catalog, so SC-001 is proven by an
// unchanged pair rather than by the error text alone.
func sqliteSnapshot(t *testing.T, d driver.Driver) []string {
	t.Helper()
	snapshot := make([]string, 0, 3)
	for _, table := range []string{"users", "orders"} {
		count, err := d.RowCount(table)
		if err != nil {
			t.Fatalf("RowCount(%s): %v", table, err)
		}
		snapshot = append(snapshot, fmt.Sprintf("%s:%d", table, count))
	}
	_, rows, err := d.Query("SELECT type || '=' || name FROM sqlite_master ORDER BY name")
	if err != nil {
		t.Fatalf("Query catalog: %v", err)
	}
	for _, row := range rows {
		snapshot = append(snapshot, fmt.Sprint(row[0]))
	}
	return snapshot
}

// TestSQLiteReadOnlyRefusesWrites is SC-001 on SQLite: reads work, every write class the
// engine distinguishes is refused, and a control connection sees the same data afterwards.
func TestSQLiteReadOnlyRefusesWrites(t *testing.T) {
	path := sqliteSeedPath(t)
	before := sqliteSnapshot(t, sqliteReadWrite(t, path))

	d := sqliteReadOnly(t, path)
	columns, rows, err := d.Query("SELECT name FROM users ORDER BY id")
	if err != nil {
		t.Fatalf("Query on a read-only connection: %v", err)
	}
	if want := []string{"name"}; !reflect.DeepEqual(columns, want) || len(rows) != 4 {
		t.Errorf("Query = %v and %d rows, want %v and 4 rows", columns, len(rows), want)
	}

	for _, statement := range []string{
		`INSERT INTO users(id, name) VALUES (99, 'readonly')`,
		`CREATE TABLE refused_ro(id INTEGER PRIMARY KEY)`,
		`DROP TABLE orders`,
	} {
		_, err := d.Exec(statement)
		if err == nil {
			t.Fatalf("%s succeeded on a read-only connection", statement)
		}
		if !driver.ReadOnlyViolation("sqlite", err) {
			t.Errorf("%s: %q is not a read-only violation", statement, err)
		}
	}

	if after := sqliteSnapshot(t, sqliteReadWrite(t, path)); !reflect.DeepEqual(after, before) {
		t.Errorf("snapshot after the refused writes = %v, want %v", after, before)
	}
}

// TestSQLiteReadOnlyEscapeAttempt is the regression the first design failed: query_only is
// a session setting a script can lower, mode=ro is a file-open flag it cannot.
func TestSQLiteReadOnlyEscapeAttempt(t *testing.T) {
	path := sqliteSeedPath(t)
	before := sqliteSnapshot(t, sqliteReadWrite(t, path))

	// One pooled connection, so the pragma lands in the session that then tries the write.
	d, err := driver.Open("sqlite://"+filepath.ToSlash(path), driver.Options{ReadOnly: true, MaxConns: 1})
	if err != nil {
		t.Fatalf("Open read-only: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})

	if _, err := d.Exec("PRAGMA query_only = OFF"); err != nil {
		t.Fatalf("PRAGMA query_only = OFF: %v", err)
	}
	_, err = d.Exec(`INSERT INTO users(id, name) VALUES (99, 'escape')`)
	if err == nil {
		t.Fatal("INSERT succeeded after PRAGMA query_only = OFF")
	}
	if !driver.ReadOnlyViolation("sqlite", err) {
		t.Errorf("INSERT after PRAGMA query_only = OFF: %q is not a read-only violation", err)
	}

	// Documented limit (contracts/cli-output.md), confirmed live: mode=ro is per file, so
	// ATTACH succeeds here and CREATE in the attached file succeeds too. Logged, never
	// asserted — jmdb does not open ATTACH paths itself.
	attached := filepath.ToSlash(filepath.Join(t.TempDir(), "attached.db"))
	if _, err := d.Exec("ATTACH DATABASE '" + attached + "' AS o"); err != nil {
		t.Logf("limit: ATTACH on a read-only connection failed: %v", err)
	} else if _, err := d.Exec("CREATE TABLE o.probe(id INTEGER)"); err != nil {
		t.Logf("limit: ATTACH succeeded, write to the attached database failed: %v", err)
	} else {
		t.Logf("limit: ATTACH succeeded, write to the attached database succeeded")
	}

	if after := sqliteSnapshot(t, sqliteReadWrite(t, path)); !reflect.DeepEqual(after, before) {
		t.Errorf("snapshot after the escape attempt = %v, want %v", after, before)
	}
}

// TestSQLiteReadOnlyMissingPath pins the consequence of mode=ro: a read-only connection
// must not create the database it was pointed at.
func TestSQLiteReadOnlyMissingPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent.db")
	d, err := driver.Open("sqlite://"+filepath.ToSlash(path), driver.Options{ReadOnly: true})
	if err == nil {
		_ = d.Close()
		t.Fatal("Open on a missing file succeeded, want a connect error")
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("stat %s = %v, want the file to stay absent (open error %v)", path, statErr, err)
	}
}

func TestOpenUnsupported(t *testing.T) {
	for _, url := range []string{"mysql://user@host/db", "mssql://host/db", "/tmp/app.duckdb"} {
		d, err := driver.Open(url, driver.Options{})
		if err == nil {
			_ = d.Close()
			t.Errorf("Open(%q) returned no error", url)
		}
	}
}
