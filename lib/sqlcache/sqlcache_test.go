package sqlcache

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver: the tools ship cgo-free.
)

const schema = `CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT);`

func openTemp(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", WriteDSN(filepath.Join(t.TempDir(), "cache.db"), time.Second, true))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	return db
}

func TestDSNEscapesURIDelimiters(t *testing.T) {
	path := "/tmp/q?m#x%20.db"
	escaped := "/tmp/q%3Fm%23x%2520.db"
	for _, dsn := range []string{ReadDSN(path, time.Second), WriteDSN(path, time.Second, true)} {
		if !strings.HasPrefix(dsn, "file:"+escaped+"?") {
			t.Fatalf("dsn lost the escaped path: %q", dsn)
		}
		if strings.Count(dsn, "?") != 1 || strings.Contains(dsn, "#") {
			t.Fatalf("dsn keeps a raw uri delimiter: %q", dsn)
		}
	}
	for _, dsn := range []string{ReadDSN(path, 1500*time.Millisecond), WriteDSN(path, 1500*time.Millisecond, true)} {
		if !strings.Contains(dsn, "_busy_timeout=1500") {
			t.Fatalf("dsn lost the busy timeout: %q", dsn)
		}
	}
}

func TestSchemaVersionRoundTrip(t *testing.T) {
	ctx := context.Background()
	db := openTemp(t)

	if version, err := SchemaVersion(ctx, db); !errors.Is(err, ErrNoMeta) || version != "" {
		t.Fatalf("version before the meta table = %q, %v, want ErrNoMeta", version, err)
	}
	if _, err := db.ExecContext(ctx, schema); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	if version, err := SchemaVersion(ctx, db); err != nil || version != "" {
		t.Fatalf("version without a stamp = %q, %v", version, err)
	}

	if err := StampVersion(ctx, db, 7); err != nil {
		t.Fatalf("stamp: %v", err)
	}
	if version, err := SchemaVersion(ctx, db); err != nil || version != "7" {
		t.Fatalf("version = %q, %v, want 7", version, err)
	}
	if err := StampVersion(ctx, db, 8); err != nil {
		t.Fatalf("restamp: %v", err)
	}
	if version, err := SchemaVersion(ctx, db); err != nil || version != "8" {
		t.Fatalf("version after a bump = %q, %v, want 8", version, err)
	}
}

func TestRemoveFilesDropsSideFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.db")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.WriteFile(path+suffix, []byte("x"), 0o600); err != nil {
			t.Fatalf("write %s: %v", suffix, err)
		}
	}
	if err := RemoveFiles(path); err != nil {
		t.Fatalf("remove: %v", err)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if _, err := os.Stat(path + suffix); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s survived: %v", suffix, err)
		}
	}
	if err := RemoveFiles(path); err != nil {
		t.Fatalf("a missing file must not fail: %v", err)
	}
}

func TestSchemaVersionReportsMissingMetaTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.db")
	db, err := sql.Open("sqlite", WriteDSN(path, time.Second, false))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)

	if _, err := SchemaVersion(context.Background(), db); !errors.Is(err, ErrNoMeta) {
		t.Fatalf("err = %v, want ErrNoMeta", err)
	}
	if _, err := db.ExecContext(context.Background(), schema); err != nil {
		t.Fatalf("schema: %v", err)
	}
	if err := StampVersion(context.Background(), db, 3); err != nil {
		t.Fatalf("stamp: %v", err)
	}
	got, err := SchemaVersion(context.Background(), db)
	if err != nil || got != "3" {
		t.Fatalf("got %q err %v, want 3", got, err)
	}
}

// A non-WAL cache stays readable where the directory is not writable; a WAL one
// would need write access to -shm, which is why WriteDSN takes the flag.
func TestNonWALCacheIsReadableInReadOnlyDir(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cache.db")
	db, err := sql.Open("sqlite", WriteDSN(path, time.Second, false))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("schema: %v", err)
	}
	if err := StampVersion(context.Background(), db, 1); err != nil {
		t.Fatalf("stamp: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	ro, err := sql.Open("sqlite", ReadDSN(path, time.Second))
	if err != nil {
		t.Fatalf("open ro: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })
	ro.SetMaxOpenConns(1)
	if got, err := SchemaVersion(context.Background(), ro); err != nil || got != "1" {
		t.Fatalf("got %q err %v, want 1", got, err)
	}
}
