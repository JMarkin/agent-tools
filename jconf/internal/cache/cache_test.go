package cache

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/sqlcache"
)

func TestPutGet(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = store.Close() }()

	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := store.Put("hello", "body", at); err != nil {
		t.Fatalf("Put: %v", err)
	}
	body, stamp, err := store.Get("hello")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if body != "body" || !stamp.Equal(at) {
		t.Fatalf("got %q at %s, want body at %s", body, stamp, at)
	}
	if rows, err := store.Count(); err != nil || rows != 1 {
		t.Fatalf("Count = %d, %v", rows, err)
	}
	if _, _, err := store.Get("missing"); errs.CodeOf(err) != errs.NotFound {
		t.Fatalf("missing key err = %v, want not_found", err)
	}
}

func TestReadOnlyMissing(t *testing.T) {
	_, err := OpenReadOnly(filepath.Join(t.TempDir(), "absent.db"))
	if code := errs.CodeOf(err); code != errs.NotFound {
		t.Fatalf("code = %d, want %d (%v)", code, errs.NotFound, err)
	}
}

func TestSchemaBumpDropsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.db")
	store, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := store.Put("hello", "body", time.Now().UTC()); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	db, err := sql.Open("sqlite", sqlcache.WriteDSN(path, busyTimeout, false))
	if err != nil {
		t.Fatalf("open raw: %v", err)
	}
	if _, err := db.Exec(`UPDATE meta SET value = '0' WHERE key = 'schema_version'`); err != nil {
		t.Fatalf("downgrade: %v", err)
	}
	_ = db.Close()

	rebuilt, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = rebuilt.Close() }()
	if rows, err := rebuilt.Count(); err != nil || rows != 0 {
		t.Fatalf("rows after rebuild = %d, %v", rows, err)
	}
}
