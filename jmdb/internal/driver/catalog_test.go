package driver_test

import (
	"database/sql"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
)

// catalogOf returns every catalog row of one object, in catalog order.
func catalogOf(objects []driver.Object, object string) []driver.Object {
	var rows []driver.Object
	for _, entry := range objects {
		if entry.Object == object {
			rows = append(rows, entry)
		}
	}
	return rows
}

// catalogHas reports whether the catalog holds this exact row.
func catalogHas(objects []driver.Object, want driver.Object) bool {
	return slices.Contains(objects, want)
}

// TestSQLiteCatalog pins the sqlite shape: empty schema, column types, views classified
// by the catalog rather than by their name.
func TestSQLiteCatalog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = db.Close() }()
	for _, stmt := range []string{
		`CREATE TABLE users(id INTEGER PRIMARY KEY, name TEXT)`,
		`CREATE TABLE "pay_orders"(id INTEGER PRIMARY KEY, total REAL)`,
		`CREATE VIEW v_users AS SELECT id, name FROM users`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}

	d, err := driver.Open("sqlite://"+path, driver.Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = d.Close() }()

	objects, err := d.Catalog()
	if err != nil {
		t.Fatalf("Catalog: %v", err)
	}
	want := []driver.Object{
		{Object: "pay_orders", Kind: "table", Column: "id", Type: "INTEGER"},
		{Object: "pay_orders", Kind: "table", Column: "total", Type: "REAL"},
		{Object: "users", Kind: "table", Column: "id", Type: "INTEGER"},
		{Object: "users", Kind: "table", Column: "name", Type: "TEXT"},
		{Object: "v_users", Kind: "view", Column: "id", Type: "INTEGER"},
		{Object: "v_users", Kind: "view", Column: "name", Type: "TEXT"},
	}
	if !slices.Equal(objects, want) {
		t.Errorf("Catalog() = %v, want %v", objects, want)
	}
}

// TestSQLiteCatalogEmpty keeps an empty database an empty result, not an error.
func TestSQLiteCatalogEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.db")
	d, err := driver.Open("sqlite://"+path, driver.Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = d.Close() }()

	objects, err := d.Catalog()
	if err != nil {
		t.Fatalf("Catalog: %v", err)
	}
	if len(objects) != 0 {
		t.Errorf("Catalog() = %v, want empty", objects)
	}
}

// catalogFixturePG builds a table and a view under unique names; the cleanup drops them
// before the driver closes, so t.Cleanup must be called after the open cleanup.
func catalogFixturePG(t *testing.T, d driver.Driver) (table, view string) {
	t.Helper()
	suffix := strconv.FormatInt(time.Now().UnixNano(), 36)
	table, view = "jmdb_pg_cat_"+suffix, "jmdb_pg_catv_"+suffix
	t.Cleanup(func() {
		if _, err := d.Exec("DROP VIEW IF EXISTS " + d.Quote(view)); err != nil {
			t.Errorf("drop view %s: %v", view, err)
		}
		if _, err := d.Exec("DROP TABLE IF EXISTS " + d.Quote(table) + " CASCADE"); err != nil {
			t.Errorf("drop table %s: %v", table, err)
		}
	})
	for _, stmt := range []string{
		"CREATE TABLE " + d.Quote(table) + " (id integer PRIMARY KEY, name text)",
		"CREATE VIEW " + d.Quote(view) + " AS SELECT id, name FROM " + d.Quote(table),
	} {
		if _, err := d.Exec(stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
	return table, view
}

// TestPostgresCatalog checks the live postgres catalog: schema name, class and types.
func TestPostgresCatalog(t *testing.T) {
	d, err := driver.Open(pgURL(t), driver.Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})

	table, view := catalogFixturePG(t, d)
	objects, err := d.Catalog()
	if err != nil {
		t.Fatalf("Catalog: %v", err)
	}
	for _, want := range []driver.Object{
		{Schema: "public", Object: table, Kind: "table", Column: "id", Type: "integer"},
		{Schema: "public", Object: table, Kind: "table", Column: "name", Type: "text"},
		{Schema: "public", Object: view, Kind: "view", Column: "id", Type: "integer"},
		{Schema: "public", Object: view, Kind: "view", Column: "name", Type: "text"},
	} {
		if !catalogHas(objects, want) {
			t.Errorf("Catalog() lacks %v, got %v", want, catalogOf(objects, want.Object))
		}
	}
	for _, object := range objects {
		if object.Schema == "pg_catalog" || object.Schema == "information_schema" {
			t.Fatalf("Catalog() reports a system row: %v", object)
		}
	}
}

// TestPostgresCatalogKeepsZeroColumnTables covers the outer join in the catalog
// query: a table with no columns is still a table row.
func TestPostgresCatalogKeepsZeroColumnTables(t *testing.T) {
	d, err := driver.Open(pgURL(t), driver.Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})

	table := "jmdb_pg_empty_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	t.Cleanup(func() {
		if _, err := d.Exec("DROP TABLE IF EXISTS " + d.Quote(table) + " CASCADE"); err != nil {
			t.Errorf("drop table %s: %v", table, err)
		}
	})
	if _, err := d.Exec("CREATE TABLE " + d.Quote(table) + " ()"); err != nil {
		t.Fatalf("create a zero-column table: %v", err)
	}

	objects, err := d.Catalog()
	if err != nil {
		t.Fatalf("Catalog: %v", err)
	}
	rows := catalogOf(objects, table)
	want := driver.Object{Schema: "public", Object: table, Kind: "table"}
	if len(rows) != 1 || rows[0] != want {
		t.Fatalf("catalog rows for %s = %v, want only %v", table, rows, want)
	}
}

// TestClickHouseCatalog checks the live clickhouse catalog: database as schema and the
// engine-derived class.
func TestClickHouseCatalog(t *testing.T) {
	d, err := driver.Open(chURL(t), driver.Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})

	suffix := strconv.FormatInt(time.Now().UnixNano(), 36)
	table, view := "jmdb_ch_cat_"+suffix, "jmdb_ch_catv_"+suffix
	t.Cleanup(func() {
		for _, object := range []string{view, table} {
			if _, err := d.Exec("DROP TABLE IF EXISTS " + d.Quote(object)); err != nil {
				t.Errorf("drop %s: %v", object, err)
			}
		}
	})
	for _, stmt := range []string{
		"CREATE TABLE " + d.Quote(table) + " (id UInt64, name String) ENGINE = MergeTree ORDER BY id",
		"CREATE VIEW " + d.Quote(view) + " AS SELECT id, name FROM " + d.Quote(table),
	} {
		if _, err := d.Exec(stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}

	objects, err := d.Catalog()
	if err != nil {
		t.Fatalf("Catalog: %v", err)
	}
	tableRows := catalogOf(objects, table)
	if len(tableRows) != 2 {
		t.Fatalf("Catalog() rows for %s = %v, want 2", table, tableRows)
	}
	if tableRows[0].Schema == "" {
		t.Errorf("schema = %q, want the clickhouse database", tableRows[0].Schema)
	}
	for _, want := range []driver.Object{
		{Object: table, Kind: "table", Column: "id", Type: "UInt64"},
		{Object: table, Kind: "table", Column: "name", Type: "String"},
		{Object: view, Kind: "view", Column: "id", Type: "UInt64"},
		{Object: view, Kind: "view", Column: "name", Type: "String"},
	} {
		want.Schema = tableRows[0].Schema
		if !catalogHas(objects, want) {
			t.Errorf("Catalog() lacks %v, got %v", want, catalogOf(objects, want.Object))
		}
	}
	for _, entry := range objects {
		if entry.Schema == "system" || entry.Schema == "INFORMATION_SCHEMA" {
			t.Fatalf("Catalog() reports a system row: %v", entry)
		}
	}
}
