package driver_test

import (
	"fmt"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
)

// pgURL returns the server to test against; stage 5 CI supplies it from docker
// compose, so an empty variable means skip rather than a hardcoded host.
func pgURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("JMDB_TEST_PG_URL")
	if url == "" {
		t.Skip("JMDB_TEST_PG_URL not set")
	}
	return url
}

// uniqueTables keeps parallel runs apart: the catalog queries look at public, so
// fixtures cannot live in their own schema.
func uniqueTables(t *testing.T, d driver.Driver) (users, orders string) {
	t.Helper()
	suffix := strconv.FormatInt(time.Now().UnixNano(), 36)
	users, orders = "jmdb_pg_users_"+suffix, "jmdb_pg_orders_"+suffix
	t.Cleanup(func() {
		for _, table := range []string{orders, users} {
			// Drop must run before the driver closes, and t.Cleanup is LIFO.
			if _, err := d.Exec("DROP TABLE IF EXISTS " + d.Quote(table) + " CASCADE"); err != nil {
				t.Errorf("drop %s: %v", table, err)
			}
		}
	})
	return users, orders
}

func TestPostgres(t *testing.T) {
	url := pgURL(t)
	d, err := driver.Open(url, driver.Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	if got := d.Name(); got != "postgres" {
		t.Fatalf("Name() = %q, want postgres", got)
	}
	users, orders := uniqueTables(t, d)

	for _, stmt := range []string{
		"CREATE TABLE " + d.Quote(users) +
			" (id integer PRIMARY KEY, name text NOT NULL, created timestamptz)",
		"CREATE TABLE " + d.Quote(orders) +
			" (id integer PRIMARY KEY, user_id integer NOT NULL REFERENCES " + d.Quote(users) +
			"(id), amount numeric(10, 2))",
		"CREATE INDEX " + d.Quote("idx_"+orders+"_user") + " ON " + d.Quote(orders) + " (user_id)",
		"CREATE UNIQUE INDEX " + d.Quote("idx_"+users+"_name") + " ON " + d.Quote(users) + " (name)",
		"INSERT INTO " + d.Quote(users) +
			" (id, name, created) VALUES (1, 'alice', '2024-01-02 03:04:05+00'), (2, 'bob', NULL)",
		"INSERT INTO " + d.Quote(orders) +
			" (id, user_id, amount) VALUES (1, 1, 9.50), (2, 2, 1.00)",
	} {
		if _, err := d.Exec(stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}

	tables, err := d.Tables()
	if err != nil {
		t.Fatalf("Tables: %v", err)
	}
	for _, table := range []string{users, orders} {
		if !slices.Contains(tables, table) {
			t.Errorf("Tables() = %v, want it to contain %s", tables, table)
		}
	}
	if !slices.IsSorted(tables) {
		t.Errorf("Tables() = %v, want it sorted", tables)
	}

	columns, err := d.Columns(orders)
	if err != nil {
		t.Fatalf("Columns: %v", err)
	}
	want := []driver.ColumnInfo{
		{Name: "id", Type: "INTEGER", IsPK: true},
		{Name: "user_id", Type: "INTEGER", FK: users + ".id"},
		{Name: "amount", Type: "NUMERIC"},
	}
	if !reflect.DeepEqual(columns, want) {
		t.Errorf("Columns(%s) = %+v, want %+v", orders, columns, want)
	}

	indexes, err := d.Indexes(orders)
	if err != nil {
		t.Fatalf("Indexes: %v", err)
	}
	wantIndex := "idx_" + orders + "_user(user_id)"
	if len(indexes) != 1 || indexes[0].String() != wantIndex {
		t.Errorf("Indexes(%s) = %v, want %s", orders, indexes, wantIndex)
	}
	userIndexes, err := d.Indexes(users)
	if err != nil {
		t.Fatalf("Indexes(%s): %v", users, err)
	}
	if len(userIndexes) != 1 || !userIndexes[0].Unique || userIndexes[0].String() != "idx_"+users+"_name(UNIQUE name)" {
		t.Errorf("Indexes(%s) = %v, want one unique index on name", users, userIndexes)
	}

	fks, err := d.ForeignKeys(orders)
	if err != nil {
		t.Fatalf("ForeignKeys: %v", err)
	}
	if len(fks) != 1 || fks[0].String() != "user_id->"+users+".id" {
		t.Errorf("ForeignKeys(%s) = %v, want user_id->%s.id", orders, fks, users)
	}

	count, err := d.RowCount(users)
	if err != nil {
		t.Fatalf("RowCount: %v", err)
	}
	if count != 2 {
		t.Errorf("RowCount(%s) = %d, want 2", users, count)
	}

	names, rows, err := d.Query("SELECT id, name, created FROM " + d.Quote(users) + " ORDER BY id")
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if fmt.Sprint(names) != "[id name created]" {
		t.Errorf("Query columns = %v", names)
	}
	if len(rows) != 2 || fmt.Sprint(rows[0][0]) != "1" || rows[0][1] != "alice" {
		t.Fatalf("Query rows = %v", rows)
	}
	if _, ok := rows[0][2].(time.Time); !ok {
		t.Errorf("timestamp cell = %T, want time.Time", rows[0][2])
	}
	// pgx decodes timestamptz in the machine's zone, so the driver pins UTC and the
	// instant survives a TZ change.
	stamp := rows[0][2].(time.Time)
	if want := time.Date(2024, time.January, 2, 3, 4, 5, 0, time.UTC); !stamp.Equal(want) || stamp.Location() != time.UTC {
		t.Errorf("timestamptz cell = %v, want %v in UTC", stamp, want)
	}
	if rows[1][2] != nil {
		t.Errorf("NULL timestamp = %v, want nil", rows[1][2])
	}

	affected, err := d.Exec("UPDATE " + d.Quote(users) + " SET name = 'zed' WHERE id = 1")
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if affected != 1 {
		t.Errorf("Exec affected = %d, want 1", affected)
	}

	names, rows, err = d.Sample(orders, 1)
	if err != nil {
		t.Fatalf("Sample: %v", err)
	}
	if fmt.Sprint(names) != "[id user_id amount]" || len(rows) != 1 {
		t.Errorf("Sample = %v %v, want one row of three columns", names, rows)
	}

	lines, err := d.Explain("SELECT * FROM " + d.Quote(orders) + " WHERE user_id = 1")
	if err != nil {
		t.Fatalf("Explain: %v", err)
	}
	if len(lines) == 0 || !strings.Contains(strings.Join(lines, "\n"), "orders") {
		t.Errorf("Explain = %v, want plan lines naming the table", lines)
	}

	if _, _, err := d.Query("SELECT * FROM no_such_table"); err == nil {
		t.Error("Query on a missing table returned no error")
	}
}

// TestPostgresReadOnly proves the per-statement read-only transaction: reads pass, every write
// shape is refused with SQLSTATE 25006, and a preceding SET cannot lift the barrier.
func TestPostgresReadOnly(t *testing.T) {
	url := pgURL(t)
	suffix := strconv.FormatInt(time.Now().UnixNano(), 36)
	table, attempted := "jmdb_pg_ro_"+suffix, "jmdb_pg_ro_created_"+suffix

	// The control handle is read-write: it owns the fixture table and reports what changed.
	control, err := driver.Open(url, driver.Options{})
	if err != nil {
		t.Fatalf("Open control: %v", err)
	}
	t.Cleanup(func() {
		if err := control.Close(); err != nil {
			t.Errorf("Close control: %v", err)
		}
	})
	t.Cleanup(func() {
		// Drop must run before the control handle closes, and t.Cleanup is LIFO.
		if _, err := control.Exec("DROP TABLE IF EXISTS " + control.Quote(table) + " CASCADE"); err != nil {
			t.Errorf("drop %s: %v", table, err)
		}
	})
	for _, stmt := range []string{
		"CREATE TABLE " + control.Quote(table) + " (id integer PRIMARY KEY)",
		"INSERT INTO " + control.Quote(table) + " (id) VALUES (1)",
	} {
		if _, err := control.Exec(stmt); err != nil {
			t.Fatalf("control exec %q: %v", stmt, err)
		}
	}

	// One pooled connection, so the escape attempt and the INSERT after it share a session.
	readOnly, err := driver.Open(url, driver.Options{ReadOnly: true, MaxConns: 1})
	if err != nil {
		t.Fatalf("Open read-only: %v", err)
	}
	t.Cleanup(func() {
		if err := readOnly.Close(); err != nil {
			t.Errorf("Close read-only: %v", err)
		}
	})

	names, rows, err := readOnly.Query("SELECT id FROM " + readOnly.Quote(table))
	if err != nil {
		t.Fatalf("Query on a read-only connection: %v", err)
	}
	if fmt.Sprint(names) != "[id]" || len(rows) != 1 || fmt.Sprint(rows[0][0]) != "1" {
		t.Errorf("Query = %v %v, want one row holding id 1", names, rows)
	}

	writes := []string{
		"INSERT INTO " + readOnly.Quote(table) + " (id) VALUES (2)",
		"UPDATE " + readOnly.Quote(table) + " SET id = 3",
		"DELETE FROM " + readOnly.Quote(table),
		"CREATE TABLE " + readOnly.Quote(attempted) + " (id integer)",
		"TRUNCATE " + readOnly.Quote(table),
	}
	for _, stmt := range writes {
		_, err := readOnly.Exec(stmt)
		if err == nil {
			t.Errorf("Exec %q on a read-only connection succeeded", stmt)
			continue
		}
		if !driver.ReadOnlyViolation("postgres", err) {
			t.Errorf("Exec %q error = %v, want SQLSTATE 25006", stmt, err)
		}
	}

	// The escape that falsified the session-GUC design: the SET succeeds, the write after it does not.
	if _, err := readOnly.Exec("SET default_transaction_read_only = off"); err != nil {
		t.Fatalf("SET default_transaction_read_only = off: %v", err)
	}
	if _, err := readOnly.Exec(writes[0]); err == nil {
		t.Error("INSERT after SET default_transaction_read_only = off succeeded")
	} else if !driver.ReadOnlyViolation("postgres", err) {
		t.Errorf("INSERT after the SET: error = %v, want SQLSTATE 25006", err)
	}

	// Explain is the third door and must take the same guarded handle.
	lines, err := readOnly.Explain("SELECT * FROM " + readOnly.Quote(table))
	if err != nil {
		t.Fatalf("Explain on a read-only connection: %v", err)
	}
	if len(lines) == 0 || !strings.Contains(strings.Join(lines, "\n"), table) {
		t.Errorf("Explain = %v, want plan lines naming %s", lines, table)
	}

	count, err := control.RowCount(table)
	if err != nil {
		t.Fatalf("control RowCount: %v", err)
	}
	if count != 1 {
		t.Errorf("row count after the refused writes = %d, want 1", count)
	}
	tables, err := control.Tables()
	if err != nil {
		t.Fatalf("control Tables: %v", err)
	}
	if !slices.Contains(tables, table) {
		t.Errorf("Tables() = %v, want it to contain %s", tables, table)
	}
	if slices.Contains(tables, attempted) {
		t.Errorf("Tables() = %v, want no %s", tables, attempted)
	}
}

// TestPostgresHooks covers what needs no server: quoting and type classes.
func TestPostgresHooks(t *testing.T) {
	d := &driver.PostgresDriver{}
	for _, test := range []struct{ ident, want string }{
		{"users", `"users"`},
		{`we"ird`, `"we""ird"`},
	} {
		if got := d.Quote(test.ident); got != test.want {
			t.Errorf("Quote(%q) = %q, want %q", test.ident, got, test.want)
		}
	}
	for _, test := range []struct{ typ, want string }{
		{"int2", driver.ClassNumeric},
		{"int4", driver.ClassNumeric},
		{"int8", driver.ClassNumeric},
		{"NUMERIC", driver.ClassNumeric},
		{"DECIMAL", driver.ClassNumeric},
		{"float4", driver.ClassNumeric},
		{"float8", driver.ClassNumeric},
		{"MONEY", driver.ClassNumeric},
		{"DOUBLE PRECISION", driver.ClassNumeric},
		{"bool", driver.ClassBool},
		{"BOOLEAN", driver.ClassBool},
		{"date", driver.ClassTemporal},
		{"time", driver.ClassTemporal},
		{"timestamp", driver.ClassTemporal},
		{"TIMESTAMP WITHOUT TIME ZONE", driver.ClassTemporal},
		{"timestamptz", driver.ClassTemporal},
		{"INTERVAL", driver.ClassTemporal},
		{"text", driver.ClassText},
		{"CHARACTER VARYING(20)", driver.ClassText},
		{"uuid", driver.ClassText},
	} {
		if got := d.TypeClass(test.typ); got != test.want {
			t.Errorf("TypeClass(%q) = %q, want %q", test.typ, got, test.want)
		}
	}
}
