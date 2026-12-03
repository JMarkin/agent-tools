package driver

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// poolOf returns the *sql.DB behind d; the pool cap is only observable there.
func poolOf(t *testing.T, d Driver) *sql.DB {
	t.Helper()
	switch typed := d.(type) {
	case *SQLiteDriver:
		return typed.db
	case *PostgresDriver:
		return typed.db
	case *ClickHouseDriver:
		return typed.db
	default:
		t.Fatalf("no pool for %T", d)
		return nil
	}
}

// openCapped opens url with a cap and closes the driver at cleanup.
func openCapped(t *testing.T, url string, maxConns int) Driver {
	t.Helper()
	d, err := Open(url, Options{MaxConns: maxConns})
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

func sqliteURL(t *testing.T, name string) string {
	t.Helper()
	return "sqlite://" + filepath.Join(t.TempDir(), name)
}

// envURL returns the server to test against; stage 5 CI supplies it, so an empty
// variable means skip rather than a hardcoded host.
func envURL(t *testing.T, key string) string {
	t.Helper()
	url := os.Getenv(key)
	if url == "" {
		t.Skip(key + " not set")
	}
	return url
}

func TestOpenCappedSQLiteAlwaysOne(t *testing.T) {
	urls := map[string]string{
		"file":   sqliteURL(t, "capped.db"),
		"memory": "sqlite://:memory:",
	}
	for name, url := range urls {
		t.Run(name, func(t *testing.T) {
			d := openCapped(t, url, 4)
			if got := poolOf(t, d).Stats().MaxOpenConnections; got != 1 {
				t.Fatalf("MaxOpenConnections = %d, want 1", got)
			}
			// One connection also keeps an in-memory schema alive between calls.
			if _, err := d.Exec("CREATE TABLE t(id INTEGER PRIMARY KEY)"); err != nil {
				t.Fatalf("Exec: %v", err)
			}
			if _, err := d.Indexes("t"); err != nil {
				t.Fatalf("Indexes: %v", err)
			}
			if tabs, err := d.Tables(); err != nil || len(tabs) != 1 {
				t.Fatalf("Tables() = %v, %v", tabs, err)
			}
			if stats := poolOf(t, d).Stats(); stats.InUse != 0 {
				t.Errorf("InUse = %d, want 0", stats.InUse)
			}
		})
	}
}

// Non-positive limits leave every engine on its database/sql defaults; the CLI never
// sends one, so a zero value cannot silently uncap or rec-cap a pool.
func TestOpenCappedNonPositive(t *testing.T) {
	for _, limit := range []int{0, -1} {
		d := openCapped(t, sqliteURL(t, "uncapped.db"), limit)
		if got := poolOf(t, d).Stats().MaxOpenConnections; got != 0 {
			t.Errorf("limit %d: MaxOpenConnections = %d, want the database/sql default", limit, got)
		}
	}
}

func TestOpenKeepsPoolDefaults(t *testing.T) {
	d, err := Open(sqliteURL(t, "default.db"), Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	if got := poolOf(t, d).Stats().MaxOpenConnections; got != 0 {
		t.Fatalf("Open capped the pool at %d, want the database/sql default", got)
	}
}

func TestOpenCappedUnsupportedURL(t *testing.T) {
	for _, url := range []string{"mysql://localhost/db", "duckdb:///tmp/x.duckdb"} {
		d, err := Open(url, Options{MaxConns: 4})
		if err == nil || d != nil {
			t.Errorf("Open(%q) = %v, %v, want a nil driver and an error", url, d, err)
		}
	}
}

// limitPool before Connect must not panic: Open can fail after the driver exists.
func TestLimitPoolDisconnected(t *testing.T) {
	(&SQLiteDriver{}).limitPool(4)
	(&PostgresDriver{}).limitPool(4)
	(&ClickHouseDriver{}).limitPool(4)
}

func TestOpenCappedPostgres(t *testing.T) {
	url := envURL(t, "JMDB_TEST_PG_URL")
	d := openCapped(t, url, 4)
	if got := poolOf(t, d).Stats().MaxOpenConnections; got != 4 {
		t.Fatalf("MaxOpenConnections = %d, want 4", got)
	}
	if _, _, err := d.Query("SELECT 1"); err != nil {
		t.Fatalf("Query: %v", err)
	}
	if stats := poolOf(t, d).Stats(); stats.InUse != 0 {
		t.Errorf("InUse = %d, want 0", stats.InUse)
	}
}

func TestOpenCappedPostgresDefault(t *testing.T) {
	url := envURL(t, "JMDB_TEST_PG_URL")
	d, err := Open(url, Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	if got := poolOf(t, d).Stats().MaxOpenConnections; got != 0 {
		t.Fatalf("Open capped the pool at %d, want the database/sql default", got)
	}
}

func TestOpenCappedClickHouse(t *testing.T) {
	url := envURL(t, "JMDB_TEST_CH_URL")
	d := openCapped(t, url, 4)
	if got := poolOf(t, d).Stats().MaxOpenConnections; got != 4 {
		t.Fatalf("MaxOpenConnections = %d, want 4", got)
	}
	if _, _, err := d.Query("SELECT 1"); err != nil {
		t.Fatalf("Query: %v", err)
	}
	if _, err := d.Tables(); err != nil {
		t.Fatalf("Tables: %v", err)
	}
	if stats := poolOf(t, d).Stats(); stats.InUse != 0 {
		t.Errorf("InUse = %d, want 0", stats.InUse)
	}
}
