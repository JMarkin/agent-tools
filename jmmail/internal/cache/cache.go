// Package cache stores synced messages in SQLite with an FTS5 index.
package cache

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver: the shipped binary stays cgo-free
)

// SchemaVersion bumps drop the cache: it is rebuildable, so no migrations.
const SchemaVersion = 2

const schema = `
CREATE TABLE IF NOT EXISTS meta (
  key TEXT PRIMARY KEY,
  value TEXT
);
CREATE TABLE IF NOT EXISTS folders (
  folder TEXT PRIMARY KEY,
  marker_json TEXT,
  full_sync_done INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS messages (
  rowid INTEGER PRIMARY KEY,
  short_id TEXT NOT NULL UNIQUE,
  id TEXT NOT NULL,
  folder TEXT NOT NULL,
  subject TEXT,
  sender TEXT,
  recipients_json TEXT NOT NULL DEFAULT '[]',
  date TEXT NOT NULL,
  is_read INTEGER NOT NULL DEFAULT 0,
  size INTEGER NOT NULL DEFAULT 0,
  has_attachments INTEGER NOT NULL DEFAULT 0,
  body_text TEXT,
  converted INTEGER NOT NULL DEFAULT 0,
  mime BLOB,
  synced_at TEXT,
  UNIQUE (id, folder)
);
CREATE INDEX IF NOT EXISTS idx_msg_folder_date ON messages (folder, date DESC);
CREATE TABLE IF NOT EXISTS attachments (
  message_id TEXT NOT NULL,
  file_name TEXT NOT NULL,
  content_type TEXT,
  size INTEGER NOT NULL DEFAULT 0,
  digest TEXT,
  kind TEXT,
  PRIMARY KEY (message_id, file_name)
);
CREATE VIRTUAL TABLE IF NOT EXISTS messages_fts USING fts5(
  subject, sender, body_text, content='messages', content_rowid='rowid'
);
CREATE TRIGGER IF NOT EXISTS messages_ai AFTER INSERT ON messages BEGIN
  INSERT INTO messages_fts(rowid, subject, sender, body_text)
  VALUES (new.rowid, new.subject, new.sender, new.body_text);
END;
CREATE TRIGGER IF NOT EXISTS messages_ad AFTER DELETE ON messages BEGIN
  INSERT INTO messages_fts(messages_fts, rowid, subject, sender, body_text)
  VALUES ('delete', old.rowid, old.subject, old.sender, old.body_text);
END;
CREATE TRIGGER IF NOT EXISTS messages_au AFTER UPDATE ON messages BEGIN
  INSERT INTO messages_fts(messages_fts, rowid, subject, sender, body_text)
  VALUES ('delete', old.rowid, old.subject, old.sender, old.body_text);
  INSERT INTO messages_fts(rowid, subject, sender, body_text)
  VALUES (new.rowid, new.subject, new.sender, new.body_text);
END;
`

// ErrNotSynced reports an absent cache file; only a write session creates it.
var ErrNotSynced = errors.New("cache not synced")

// Cache is the read-only view of one account's database plus its attachments.
// It cannot write: every write lives on Writer and needs the cache lock.
type Cache struct {
	DB              *sql.DB
	Path            string
	AttachmentsPath string
}

// DefaultPath returns the account database path under XDG_CACHE_HOME.
func DefaultPath(account string) string {
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			base = "."
		} else {
			base = filepath.Join(home, ".cache")
		}
	}
	return filepath.Join(base, "jmmail", account+".db")
}

// Open returns the read-only handle. It creates, alters and removes nothing, so
// a missing cache reports ErrNotSynced instead of building one.
func Open(path string, busy time.Duration) (*Cache, error) {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNotSynced
		}
		return nil, fmt.Errorf("stat cache: %w", err)
	}
	db, err := sql.Open("sqlite", readDSN(path, busy))
	if err != nil {
		return nil, fmt.Errorf("open cache: %w", err)
	}
	db.SetMaxOpenConns(1)
	return &Cache{
		DB:              db,
		Path:            path,
		AttachmentsPath: attachmentsPath(path),
	}, nil
}

// readDSN needs the file: prefix: the driver ignores URI parameters otherwise.
func readDSN(path string, busy time.Duration) string {
	return "file:" + dsnPath(path) + "?mode=ro&_busy_timeout=" + busyMillis(busy)
}

// writeDSN asks for WAL: it is what lets readers answer while a write is open.
func writeDSN(path string, busy time.Duration) string {
	return "file:" + dsnPath(path) + "?_busy_timeout=" + busyMillis(busy) +
		"&_journal_mode=WAL&_synchronous=NORMAL"
}

// dsnPath escapes the URI delimiters, so a path holding ? or # stays one path.
func dsnPath(path string) string {
	return strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23").Replace(path)
}

func busyMillis(busy time.Duration) string {
	return strconv.FormatInt(busy.Milliseconds(), 10)
}

func attachmentsPath(path string) string {
	return filepath.Join(filepath.Dir(path), "attachments")
}

// Close closes the database.
func (c *Cache) Close() error { return c.DB.Close() }

// Meta reads a meta value; a missing key returns "".
func (c *Cache) Meta(key string) (string, error) {
	var value string
	err := c.DB.QueryRow("SELECT value FROM meta WHERE key = ?", key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return value, err
}

// ShortID is the stable 7-hex handle agents use instead of a long server item id.
// The folder is part of the hash so equal ids in two folders stay distinct.
func ShortID(folder, serverID string) string { return ShortIDSalted(folder, serverID, 0) }

// ShortIDSalted rehashes a colliding handle; the salt travels with the stored row.
func ShortIDSalted(folder, serverID string, salt int) string {
	input := folder + "\x00" + serverID
	if salt > 0 {
		input += "\x00" + strconv.Itoa(salt)
	}
	sum := sha256.Sum256([]byte(input))
	return hex.EncodeToString(sum[:])[:7]
}
