// Package cache stores synced messages in SQLite with an FTS5 index.
package cache

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver: the shipped binary stays cgo-free

	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/sqlcache"
)

// SchemaVersion is the layout this binary writes. A version 1 or version 2 file is
// upgraded in place; anything else still follows the rebuild policy.
const SchemaVersion = 3

// MetaUpgraded records the version a file was upgraded from, so a command can warn
// that older rows are not grouped yet. Only the migration writes it.
const MetaUpgraded = "schema_upgraded"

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
  conversation_id TEXT,
  message_id TEXT,
  in_reply_to TEXT,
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

// DefaultPath returns the account database path under XDG_CACHE_HOME; without a
// HOME it keeps the cache under the working directory, as it always did.
func DefaultPath(account string) string {
	base := libconfig.CacheDir()
	if libconfig.Home() == "." && os.Getenv("XDG_CACHE_HOME") == "" {
		base = ""
	}
	return filepath.Join(base, "jmmail", account+".db")
}

// Open returns the read-only handle. It creates and removes nothing, so a missing
// cache reports ErrNotSynced instead of building one. An older cache is upgraded
// in place first: the file is local state, and no query may run on a half-upgraded
// schema.
func Open(path string, busy time.Duration) (*Cache, error) {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNotSynced
		}
		return nil, fmt.Errorf("stat cache: %w", err)
	}
	if err := upgradeFile(context.Background(), path, busy); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", sqlcache.ReadDSN(path, busy))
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
