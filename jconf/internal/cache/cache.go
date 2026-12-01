// Package cache keeps command results in SQLite. The file is rebuildable, so a
// schema bump drops it instead of migrating.
package cache

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver: the shipped binary stays cgo-free.

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// SchemaVersion bumps drop the file; nothing here is worth migrating.
const SchemaVersion = 1

const schema = `
CREATE TABLE IF NOT EXISTS meta (
  key   TEXT PRIMARY KEY,
  value TEXT
);
CREATE TABLE IF NOT EXISTS results (
  key        TEXT PRIMARY KEY,
  body       TEXT NOT NULL,
  fetched_at TEXT NOT NULL
);
`

// Cache is one open SQLite file.
type Cache struct {
	path string
	db   *sql.DB
}

// Open prepares the cache for writes: it creates the directory, drops a file
// from another schema and applies the current one.
func Open(path string) (*Cache, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, errs.Wrap(errs.Failure, err, "create cache dir %s", filepath.Dir(path))
	}
	if err := dropIfStale(path); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn(path, false))
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "open cache %s", path)
	}
	db.SetMaxOpenConns(1) // one connection keeps the writer lock honest.
	c := &Cache{path: path, db: db}
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, errs.Wrap(errs.Failure, err, "apply cache schema")
	}
	if err := c.setVersion(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return c, nil
}

// OpenReadOnly opens an existing cache; a missing or stale file means "build it first".
func OpenReadOnly(path string) (*Cache, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, errs.New(errs.NotFound, "no cache at %s", path).
			WithHint("run a command that fetches data first")
	}
	db, err := sql.Open("sqlite", dsn(path, true))
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "open cache %s", path)
	}
	db.SetMaxOpenConns(1)
	c := &Cache{path: path, db: db}
	version, err := c.Version()
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	if version != SchemaVersion {
		_ = db.Close()
		return nil, errs.New(errs.NotFound, "cache schema %d, want %d", version, SchemaVersion).
			WithHint("delete %s and let it rebuild", path)
	}
	return c, nil
}

// Path is the file this cache owns.
func (c *Cache) Path() string { return c.path }

// Close releases the database handle.
func (c *Cache) Close() error { return c.db.Close() }

// Version reports the schema version stored in the file.
func (c *Cache) Version() (int, error) {
	var raw string
	if err := c.db.QueryRow(`SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&raw); err != nil {
		return 0, errs.Wrap(errs.NotFound, err, "read cache schema")
	}
	version, err := strconv.Atoi(raw)
	if err != nil {
		return 0, errs.Wrap(errs.Failure, err, "cache schema %q", raw)
	}
	return version, nil
}

// Put stores body under key, replacing an older row.
func (c *Cache) Put(key, body string, at time.Time) error {
	_, err := c.db.Exec(`INSERT INTO results(key, body, fetched_at) VALUES(?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET body = excluded.body, fetched_at = excluded.fetched_at`,
		key, body, at.UTC().Format(time.RFC3339))
	if err != nil {
		return errs.Wrap(errs.Failure, err, "write cache row %q", key)
	}
	return nil
}

// Get reads one row; a missing key is not_found.
func (c *Cache) Get(key string) (string, time.Time, error) {
	var body, at string
	err := c.db.QueryRow(`SELECT body, fetched_at FROM results WHERE key = ?`, key).Scan(&body, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, errs.New(errs.NotFound, "no cache row %q", key)
	}
	if err != nil {
		return "", time.Time{}, errs.Wrap(errs.Failure, err, "read cache row %q", key)
	}
	stamp, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return "", time.Time{}, errs.Wrap(errs.Failure, err, "cache row %q timestamp", key)
	}
	return body, stamp, nil
}

// Count reports stored rows.
func (c *Cache) Count() (int, error) {
	var rows int
	if err := c.db.QueryRow(`SELECT count(*) FROM results`).Scan(&rows); err != nil {
		return 0, errs.Wrap(errs.Failure, err, "count cache rows")
	}
	return rows, nil
}

// dsn keeps one connection busy-waiting instead of failing on a concurrent writer.
func dsn(path string, readOnly bool) string {
	mode := "rwc"
	if readOnly {
		mode = "ro"
	}
	return "file:" + path + "?mode=" + mode + "&_pragma=busy_timeout(5000)"
}

// setVersion records the schema this binary works with.
func (c *Cache) setVersion() error {
	_, err := c.db.Exec(`INSERT INTO meta(key, value) VALUES('schema_version', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, strconv.Itoa(SchemaVersion))
	if err != nil {
		return errs.Wrap(errs.Failure, err, "record cache schema")
	}
	return nil
}

// dropIfStale deletes a file written by another schema; the cache is rebuildable.
func dropIfStale(path string) error {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	db, err := sql.Open("sqlite", dsn(path, true))
	if err != nil {
		return errs.Wrap(errs.Failure, err, "inspect cache %s", path)
	}
	defer func() { _ = db.Close() }()
	var raw string
	err = db.QueryRow(`SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&raw)
	if err == nil && raw == strconv.Itoa(SchemaVersion) {
		return nil
	}
	return drop(path)
}

// drop removes the database and its write-ahead files.
func drop(path string) error {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return errs.Wrap(errs.Failure, err, "drop stale cache %s", path)
		}
	}
	return nil
}
