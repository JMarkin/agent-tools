package cache

import (
	"database/sql"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/sqlcache"
)

// legacyTable is the messages layout every pre-conversation binary wrote: no
// conversation columns, and every row an agent could already be quoting.
const legacyTable = `
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT);
CREATE TABLE messages (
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
`

// brokenV1Table is a version-1 file whose messages table lacks the columns this
// binary reads, so the upgrade cannot keep it.
const brokenV1Table = `
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT);
CREATE TABLE messages (
  short_id TEXT NOT NULL UNIQUE,
  id TEXT NOT NULL,
  folder TEXT NOT NULL,
  subject TEXT,
  sender TEXT,
  date TEXT NOT NULL,
  body_text TEXT,
  synced_at TEXT
);
`

// writeLegacyCache builds an older cache shape with rows to lose, stamped with
// the version a binary of that age wrote.
func writeLegacyCache(t *testing.T, path, version, table string, rows int) {
	t.Helper()
	db := openTestDB(t, path)
	if _, err := db.Exec(table); err != nil {
		t.Fatalf("create version-%s schema: %v", version, err)
	}
	if _, err := db.Exec(`INSERT INTO meta(key, value) VALUES('schema_version', ?)`, version); err != nil {
		t.Fatalf("stamp version %s: %v", version, err)
	}
	for i := range rows {
		id := strconv.Itoa(i + 1)
		if _, err := db.Exec(`INSERT INTO messages (short_id, id, folder, subject, sender, date,
			body_text, synced_at) VALUES (?, ?, 'Inbox', ?, 'ip@example.com',
			'2026-11-12T09:14', 'тело', '2026-11-13T09:00:00Z')`,
			ShortID("Inbox", id), id, "subject "+id); err != nil {
			t.Fatalf("seed row: %v", err)
		}
	}
}

func writeV2Cache(t *testing.T, path string, rows int) {
	t.Helper()
	writeLegacyCache(t, path, "2", legacyTable, rows)
}

func writeV1Cache(t *testing.T, path string, rows int) {
	t.Helper()
	writeLegacyCache(t, path, "1", legacyTable, rows)
}

func openTestDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", sqlcache.WriteDSN(path, time.Second, true))
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// fileVersion reads the meta stamp straight from the file, bypassing the code
// under test so a failed migration cannot hide behind it.
func fileVersion(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", sqlcache.ReadDSN(path, time.Second))
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = db.Close() }()
	value, err := sqlcache.SchemaVersion(t.Context(), db)
	if err != nil {
		t.Fatalf("read version: %v", err)
	}
	return value
}

func countRows(t *testing.T, path string) int {
	t.Helper()
	db := openTestDB(t, path)
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM messages`).Scan(&count); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return count
}

func hasColumn(t *testing.T, path, column string) bool {
	t.Helper()
	db := openTestDB(t, path)
	var count int
	if err := db.QueryRow(
		`SELECT count(*) FROM pragma_table_info('messages') WHERE name = ?`, column).Scan(&count); err != nil {
		t.Fatalf("read table info: %v", err)
	}
	return count > 0
}

func TestUpgradeKeepsEveryRowInPlace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mail.db")
	writeV2Cache(t, path, 3)

	store, err := Open(path, time.Second)
	if err != nil {
		t.Fatalf("open a version-2 cache: %v", err)
	}
	defer func() { _ = store.Close() }()

	if got := fileVersion(t, path); got != "3" {
		t.Fatalf("version = %q, want 3", got)
	}
	if count := countRows(t, path); count != 3 {
		t.Fatalf("rows = %d, want the 3 stored messages", count)
	}
	msg, err := store.Message(t.Context(), "Inbox", "1")
	if err != nil || msg == nil {
		t.Fatalf("read an upgraded row: %v", err)
	}
	if msg.BodyText != "тело" || msg.ConversationID != "" || msg.MessageID != "" || msg.InReplyTo != "" {
		t.Fatalf("upgraded row = %+v", msg)
	}
	if upgraded, err := store.Meta(MetaUpgraded); err != nil || upgraded == "" {
		t.Fatalf("upgrade marker = %q, %v", upgraded, err)
	}

	writer, err := OpenWriter(t.Context(), path, time.Second)
	if err != nil {
		t.Fatalf("open writer after the upgrade: %v", err)
	}
	defer func() { _ = writer.Close() }()
	if writer.Rebuilt {
		t.Fatal("an upgraded cache must not be rebuilt")
	}
	if count := countRows(t, path); count != 3 {
		t.Fatalf("rows after a write session = %d", count)
	}
}

// TestUpgradeFromVersion1KeepsEveryRow covers the oldest stamped layout: the
// same add-column step serves it, so a version-1 file keeps its mail offline.
func TestUpgradeFromVersion1KeepsEveryRow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mail.db")
	writeV1Cache(t, path, 3)

	store, err := Open(path, time.Second)
	if err != nil {
		t.Fatalf("open a version-1 cache: %v", err)
	}
	defer func() { _ = store.Close() }()

	if got := fileVersion(t, path); got != "3" {
		t.Fatalf("version = %q, want 3", got)
	}
	if count := countRows(t, path); count != 3 {
		t.Fatalf("rows = %d, want the 3 stored messages", count)
	}
	msg, err := store.Message(t.Context(), "Inbox", "1")
	if err != nil || msg == nil {
		t.Fatalf("read an upgraded row: %v", err)
	}
	if msg.BodyText != "тело" || msg.MessageID != "" {
		t.Fatalf("upgraded row = %+v", msg)
	}
	if upgraded, err := store.Meta(MetaUpgraded); err != nil || upgraded != "1->3" {
		t.Fatalf("upgrade marker = %q, %v", upgraded, err)
	}

	writer, err := OpenWriter(t.Context(), path, time.Second)
	if err != nil {
		t.Fatalf("open writer after the upgrade: %v", err)
	}
	defer func() { _ = writer.Close() }()
	if writer.Rebuilt {
		t.Fatal("an upgraded cache must not be rebuilt")
	}
}

// TestVersion1WithAnIncompatibleLayoutIsReported pins the guard: a version-1
// file this binary cannot upgrade reports why and keeps every row on disk.
func TestVersion1WithAnIncompatibleLayoutIsReported(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mail.db")
	writeLegacyCache(t, path, "1", brokenV1Table, 2)

	store, openErr := Open(path, time.Second)
	if openErr == nil {
		_ = store.Close()
		t.Fatal("an unupgradable version-1 cache must report an error")
	}
	if errs.Code(openErr) != errs.CodeConfig {
		t.Fatalf("code = %d, want config (%v)", errs.Code(openErr), openErr)
	}
	for _, want := range []string{"not upgradable", "mime", "recipients_json"} {
		if !strings.Contains(openErr.Error(), want) {
			t.Fatalf("error = %q, want it to name %q", openErr, want)
		}
	}
	if _, writeErr := OpenWriter(t.Context(), path, time.Second); writeErr == nil {
		t.Fatal("an unupgradable version-1 cache must fail the write open too")
	}
	if got := fileVersion(t, path); got != "1" {
		t.Fatalf("version = %q, want the untouched 1", got)
	}
	if count := countRows(t, path); count != 2 {
		t.Fatalf("rows = %d, want the 2 stored messages kept", count)
	}
}

func TestFailedUpgradeRollsBackAndStaysVersion2(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mail.db")
	writeV2Cache(t, path, 2)

	previous := migrations[2]
	migrations[2] = append(append([]string{}, previous...), `ALTER TABLE absent_table ADD COLUMN x TEXT`)
	t.Cleanup(func() { migrations[2] = previous })

	if store, err := Open(path, time.Second); err == nil {
		_ = store.Close()
		t.Fatal("a failed upgrade must report an error")
	}
	if got := fileVersion(t, path); got != "2" {
		t.Fatalf("version = %q, want the 2 it started with", got)
	}
	if hasColumn(t, path, "conversation_id") {
		t.Fatal("a rolled-back upgrade left a column behind")
	}
	if count := countRows(t, path); count != 2 {
		t.Fatalf("rows = %d, want 2", count)
	}

	migrations[2] = previous
	store, err := Open(path, time.Second)
	if err != nil {
		t.Fatalf("the retry after a failed upgrade must work: %v", err)
	}
	defer func() { _ = store.Close() }()
	if got := fileVersion(t, path); got != "3" {
		t.Fatalf("version after the retry = %q", got)
	}
}

func TestNewerVersionIsReportedAndKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mail.db")
	writer, err := OpenWriter(t.Context(), path, time.Second)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := writer.UpsertMessage(t.Context(), sampleMessage("1", "Inbox")); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := writer.DB.Exec("UPDATE meta SET value = '4' WHERE key = 'schema_version'"); err != nil {
		t.Fatalf("stamp a newer version: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	if store, openErr := Open(path, time.Second); openErr == nil {
		_ = store.Close()
		t.Fatal("a newer cache version must fail the read open")
	} else if errs.Code(openErr) != errs.CodeConfig {
		t.Fatalf("code = %d, want config (%v)", errs.Code(openErr), openErr)
	}
	if _, writeErr := OpenWriter(t.Context(), path, time.Second); writeErr == nil {
		t.Fatal("a newer cache version must fail the write open")
	}
	if got := fileVersion(t, path); got != "4" {
		t.Fatalf("version = %q, want the untouched 4", got)
	}
	if count := countRows(t, path); count != 1 {
		t.Fatalf("rows = %d, want the stored message", count)
	}
}

func TestUpgradeLockContentionReportsAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mail.db")
	writeV2Cache(t, path, 1)

	holder, err := (&Cache{Path: path}).Lock(time.Second)
	if err != nil {
		t.Fatalf("hold the lock: %v", err)
	}
	defer func() { _ = holder.Unlock() }()

	store, openErr := Open(path, 50*time.Millisecond)
	if openErr == nil {
		_ = store.Close()
		t.Fatal("an upgrade without the lock must fail")
	}
	if errs.Code(openErr) != errs.CodeBusy {
		t.Fatalf("code = %d, want busy (%v)", errs.Code(openErr), openErr)
	}
	if got := fileVersion(t, path); got != "2" {
		t.Fatalf("version = %q, want the untouched 2", got)
	}
}
