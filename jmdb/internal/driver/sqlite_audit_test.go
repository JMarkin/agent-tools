package driver

import (
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// indexReadDeadline fails the test instead of hanging when a worker starves the pool.
const indexReadDeadline = 10 * time.Second

// auditSQLite seeds a table with more indexes than connections the cap allows.
func auditSQLite(t *testing.T) *SQLiteDriver {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.db")
	handle, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer closeQuietly(handle)

	for _, stmt := range []string{
		`CREATE TABLE events(id INTEGER PRIMARY KEY, code TEXT UNIQUE, kind TEXT, at INTEGER)`,
		`CREATE INDEX idx_events_kind ON events(kind)`,
		`CREATE INDEX idx_events_kind_at ON events(kind, at)`,
		`CREATE UNIQUE INDEX idx_events_lower ON events(lower(code))`,
		`INSERT INTO events(id, code, kind, at) VALUES (1, 'a', 'x', 7)`,
	} {
		if _, err := handle.Exec(stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}

	d, err := OpenWithLimit("sqlite://"+path, 4)
	if err != nil {
		t.Fatalf("OpenWithLimit: %v", err)
	}
	sqlite, ok := d.(*SQLiteDriver)
	if !ok {
		t.Fatalf("OpenWithLimit returned %T, want *SQLiteDriver", d)
	}
	t.Cleanup(func() {
		if err := sqlite.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return sqlite
}

// sqliteIndexNames reads the expected order from index_list on the same handle.
func sqliteIndexNames(t *testing.T, handle *sql.DB) []string {
	t.Helper()
	rows, err := handle.Query(`PRAGMA index_list("events")`)
	if err != nil {
		t.Fatalf("index_list: %v", err)
	}
	defer closeQuietly(rows)

	var names []string
	for rows.Next() {
		var (
			seq, unique, partial int64
			name, origin         string
		)
		if err := rows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
			t.Fatalf("scan index_list: %v", err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("index_list err: %v", err)
	}
	return names
}

// readIndexes runs Indexes on a goroutine so a nested cursor shows up as a timeout.
func readIndexes(t *testing.T, d *SQLiteDriver) ([]IndexInfo, error) {
	t.Helper()
	type result struct {
		indexes []IndexInfo
		err     error
	}
	done := make(chan result, 1)
	go func() {
		indexes, err := d.Indexes("events")
		done <- result{indexes: indexes, err: err}
	}()
	select {
	case got := <-done:
		return got.indexes, got.err
	case <-time.After(indexReadDeadline):
		t.Fatal("Indexes blocked with one connection")
		return nil, nil
	}
}

func TestSQLiteIndexesOnOneConnection(t *testing.T) {
	d := auditSQLite(t)
	if got := d.db.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("MaxOpenConnections = %d, want 1", got)
	}
	wantOrder := sqliteIndexNames(t, d.db)

	indexes, err := readIndexes(t, d)
	if err != nil {
		t.Fatalf("Indexes: %v", err)
	}

	names := make([]string, len(indexes))
	for i, index := range indexes {
		names[i] = index.Name
	}
	if !reflect.DeepEqual(names, wantOrder) {
		t.Fatalf("Indexes order = %v, want %v", names, wantOrder)
	}
	if len(indexes) != 4 {
		t.Fatalf("Indexes returned %d indexes, want 4", len(indexes))
	}

	byName := make(map[string]IndexInfo, len(indexes))
	for _, index := range indexes {
		byName[index.Name] = index
	}
	checks := []struct {
		name    string
		columns []string
		unique  bool
	}{
		{name: "idx_events_kind", columns: []string{"kind"}},
		{name: "idx_events_kind_at", columns: []string{"kind", "at"}},
		{name: "idx_events_lower", columns: []string{""}, unique: true},
		{name: "sqlite_autoindex_events_1", columns: []string{"code"}, unique: true},
	}
	for _, check := range checks {
		got, ok := byName[check.name]
		if !ok {
			t.Fatalf("index %q missing", check.name)
		}
		if !reflect.DeepEqual(got.Columns, check.columns) || got.Unique != check.unique {
			t.Errorf("%s = %v unique=%v, want %v unique=%v",
				check.name, got.Columns, got.Unique, check.columns, check.unique)
		}
	}
	if stats := d.db.Stats(); stats.InUse != 0 {
		t.Errorf("InUse = %d after Indexes, want 0", stats.InUse)
	}
}

func TestSQLiteIndexesErrorPathReusesPool(t *testing.T) {
	d := auditSQLite(t)
	if _, err := readIndexes(t, d); err != nil {
		t.Fatalf("Indexes: %v", err)
	}
	// A missing table returns no indexes, so the closed handle is the reachable error.
	if err := d.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := readIndexes(t, d); err == nil {
		t.Fatal("Indexes on a closed driver returned no error")
	}
	if _, err := readIndexes(t, d); err == nil {
		t.Fatal("second Indexes after an error returned no error")
	}
}
