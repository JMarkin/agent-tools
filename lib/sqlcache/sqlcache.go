// Package sqlcache holds the SQLite file mechanics jconf and jmmail share: the
// driver DSN, the schema version stamped in the meta table, and side-file
// removal. Open policy stays per tool.
package sqlcache

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// ErrNoMeta means the file exists but carries no meta table yet.
var ErrNoMeta = errors.New("no meta table")

// ReadDSN needs the file: prefix: the driver ignores URI parameters otherwise.
func ReadDSN(path string, busy time.Duration) string {
	return "file:" + escapePath(path) + "?mode=ro&_busy_timeout=" + millis(busy)
}

// WriteDSN takes wal for the tools whose readers must answer during a write.
// WAL is persistent, so a WAL file cannot be read from a read-only directory.
func WriteDSN(path string, busy time.Duration, wal bool) string {
	dsn := "file:" + escapePath(path) + "?_busy_timeout=" + millis(busy)
	if wal {
		dsn += "&_journal_mode=WAL&_synchronous=NORMAL"
	}
	return dsn
}

// escapePath escapes the URI delimiters, so a path holding ? or # stays one path.
func escapePath(path string) string {
	return strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23").Replace(path)
}

func millis(busy time.Duration) string {
	return strconv.FormatInt(busy.Milliseconds(), 10)
}

// SchemaVersion reads the stamped schema version; "" means the file carries no
// stamp yet, either no meta table or no row in it.
func SchemaVersion(ctx context.Context, db *sql.DB) (string, error) {
	var tables int
	err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'meta'`).Scan(&tables)
	if err != nil {
		return "", fmt.Errorf("probe meta table: %w", err)
	}
	if tables == 0 {
		return "", ErrNoMeta
	}
	var version string
	err = db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read schema version: %w", err)
	}
	return version, nil
}

// StampVersion records the schema version this binary writes.
func StampVersion(ctx context.Context, db *sql.DB, version int) error {
	_, err := db.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES('schema_version', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, strconv.Itoa(version))
	if err != nil {
		return fmt.Errorf("stamp schema version: %w", err)
	}
	return nil
}

// RemoveFiles drops the database and its write-ahead side files.
func RemoveFiles(path string) error {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove %s%s: %w", path, suffix, err)
		}
	}
	return nil
}
