package cache

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
)

// newCache opens one temp cache: the read handle plus an open write session.
func newCache(t *testing.T) (*Cache, *Writer) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mail.db")
	writer, err := OpenWriter(t.Context(), path, time.Second)
	if err != nil {
		t.Fatalf("open writer: %v", err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	reader, err := Open(path, time.Second)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = reader.Close() })
	return reader, writer
}

func TestShortIDIsStableAndShort(t *testing.T) {
	serverID := "AAMkADU2YjM0ZjEwLWIwOWYtNDg3Yy1hYjM0LTYwOWYzZjEwYjM0ZgBGAAAAAAD"
	first := ShortID("Inbox", serverID)
	if len(first) != 7 {
		t.Fatalf("len = %d, want 7", len(first))
	}
	if second := ShortID("Inbox", serverID); second != first {
		t.Errorf("not stable: %q vs %q", first, second)
	}
	if other := ShortID("Inbox", serverID+"x"); other == first {
		t.Error("different ids must not collide")
	}
}

func TestShortIDScopesByFolder(t *testing.T) {
	// IMAP reuses UIDs across folders, so the folder has to be in the hash.
	if ShortID("Inbox", "42") == ShortID("Sent", "42") {
		t.Fatal("same server id in two folders produced one handle")
	}
}

func TestShortIDSaltBreaksCollision(t *testing.T) {
	plain := ShortID("Inbox", "42")
	for salt := 1; salt < 5; salt++ {
		if salted := ShortIDSalted("Inbox", "42", salt); salted == plain {
			t.Fatalf("salt %d repeated the plain handle", salt)
		}
	}
	first := ShortIDSalted("Inbox", "42", 1)
	if second := ShortIDSalted("Inbox", "42", 1); second != first {
		t.Fatal("salted handle must stay stable for one salt")
	}
}

func TestMetaRoundTrip(t *testing.T) {
	store, writer := newCache(t)
	if err := writer.SetMeta("auth_login", "user@example.com"); err != nil {
		t.Fatalf("set: %v", err)
	}
	value, err := store.Meta("auth_login")
	if err != nil || value != "user@example.com" {
		t.Fatalf("meta = %q, %v", value, err)
	}
	if missing, err := store.Meta("absent"); err != nil || missing != "" {
		t.Fatalf("missing meta = %q, %v", missing, err)
	}
}

func TestStampWritesSchemaVersion(t *testing.T) {
	store, writer := newCache(t)
	if err := writer.Stamp(t.Context()); err != nil {
		t.Fatalf("stamp: %v", err)
	}
	value, err := store.Meta("schema_version")
	if err != nil || value != "3" {
		t.Fatalf("version = %q, %v", value, err)
	}
}

func TestOpenWriterDropsStaleSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mail.db")
	first, err := OpenWriter(t.Context(), path, time.Second)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if first.Rebuilt {
		t.Error("a new cache is not a rebuild")
	}
	if _, err := first.UpsertMessage(t.Context(), sampleMessage("1", "Inbox")); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if _, err := first.DB.Exec("UPDATE meta SET value = '0' WHERE key = 'schema_version'"); err != nil {
		t.Fatalf("age schema: %v", err)
	}
	_ = first.Close()

	rebuilt, err := OpenWriter(t.Context(), path, time.Second)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = rebuilt.Close() }()
	if !rebuilt.Rebuilt {
		t.Error("expected the stale cache to be reported as rebuilt")
	}
	var count int
	if err := rebuilt.DB.QueryRow("SELECT count(*) FROM messages").Scan(&count); err != nil {
		t.Fatalf("messages table missing after the rebuild: %v", err)
	}
	if count != 0 {
		t.Fatalf("messages = %d, want the rebuild to drop the old rows", count)
	}
}

func TestOpenWriterKeepsCurrentSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mail.db")
	first, err := OpenWriter(t.Context(), path, time.Second)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	_ = first.Close()

	reopened, err := OpenWriter(t.Context(), path, time.Second)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = reopened.Close() }()
	if reopened.Rebuilt {
		t.Error("a current schema must not be dropped")
	}
}

func TestOpenMissingCacheIsNotSynced(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mail.db")
	if _, err := Open(path, time.Second); !errors.Is(err, ErrNotSynced) {
		t.Fatalf("err = %v, want ErrNotSynced", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read cache dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("a read created %d files, want none", len(entries))
	}
}

func TestReadHandleRejectsWrites(t *testing.T) {
	store, _ := newCache(t)
	_, err := store.DB.Exec("UPDATE meta SET value = '9' WHERE key = 'schema_version'")
	if err == nil {
		t.Fatal("the read handle must not write")
	}
	if want := "readonly database"; !strings.Contains(strings.ToLower(err.Error()), want) {
		t.Fatalf("err = %q, want the driver's read-only error", err)
	}
}

func TestReadsAnswerDuringWriteTransaction(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "mail.db")
	writer, err := OpenWriter(ctx, path, time.Second)
	if err != nil {
		t.Fatalf("open writer: %v", err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	if _, err := writer.UpsertMessage(ctx, sampleMessage("1", "Inbox")); err != nil {
		t.Fatalf("insert: %v", err)
	}

	if _, err := writer.DB.Exec("BEGIN IMMEDIATE"); err != nil {
		t.Fatalf("begin: %v", err)
	}
	// The cleanup closes the writer after this rollback releases the transaction.
	defer func() { _, _ = writer.DB.Exec("ROLLBACK") }()
	if _, err := writer.DB.Exec(
		`INSERT INTO messages (short_id, id, folder, subject, date)
		 VALUES ('pending', '2', 'Inbox', 'pending', '2026-11-12T09:14')`); err != nil {
		t.Fatalf("insert in transaction: %v", err)
	}

	reader, err := Open(path, time.Second)
	if err != nil {
		t.Fatalf("open reader during the write: %v", err)
	}
	defer func() { _ = reader.Close() }()
	rows, err := reader.List(ctx, ListFilter{})
	if err != nil {
		t.Fatalf("list during the write: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want the 1 committed row", len(rows))
	}
}

func TestReadDoesNotDeleteBusyCache(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "mail.db")
	writer, err := OpenWriter(ctx, path, time.Second)
	if err != nil {
		t.Fatalf("open writer: %v", err)
	}
	if _, err := writer.UpsertMessage(ctx, sampleMessage("1", "Inbox")); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}

	busy, err := Open(path, time.Second)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = busy.Close() }()
	held, err := busy.Lock(time.Second)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}

	reader, err := Open(path, time.Second)
	if err != nil {
		t.Fatalf("open while the cache is busy: %v", err)
	}
	rows, listErr := reader.List(ctx, ListFilter{})
	closeErr := reader.Close()
	if listErr != nil || closeErr != nil {
		t.Fatalf("list = %v, close = %v", listErr, closeErr)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want the cached row", len(rows))
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the busy cache was deleted: %v", err)
	}
	if err := held.Unlock(); err != nil {
		t.Fatalf("unlock: %v", err)
	}

	session, err := OpenWriter(ctx, path, time.Second)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = session.Close() }()
	if session.Rebuilt {
		t.Error("the read damaged the schema version, so the writer rebuilt the file")
	}
}

func TestWithWriteDoesNotRebuildAStaleCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mail.db")
	writer, err := OpenWriter(t.Context(), path, time.Second)
	if err != nil {
		t.Fatalf("open writer: %v", err)
	}
	if _, err := writer.DB.Exec("UPDATE meta SET value = '0' WHERE key = 'schema_version'"); err != nil {
		t.Fatalf("age schema: %v", err)
	}
	_ = writer.Close()
	reader, err := Open(path, time.Second)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = reader.Close() }()

	err = reader.WithWrite(t.Context(), time.Second, func(*Writer) error {
		t.Error("a read must never rebuild the cache it is answering from")
		return nil
	})
	if err == nil {
		t.Fatal("expected a stale cache to be refused by a read-side write")
	}
	if !strings.Contains(err.Error(), "run jmmail sync") {
		t.Fatalf("err = %v, want an instruction to sync", err)
	}
	if _, statErr := os.Stat(reader.Path); statErr != nil {
		t.Fatalf("the cache file must survive: %v", statErr)
	}
}

func TestProbeReportsCorruptionNotBusy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mail.db")
	if err := os.WriteFile(path, []byte("not a database"), 0o600); err != nil {
		t.Fatalf("write garbage: %v", err)
	}
	writer, err := OpenWriter(t.Context(), path, time.Second)
	if err == nil {
		_ = writer.Close()
		t.Fatal("expected a corrupt cache to fail the open")
	}
	if errs.Code(err) == errs.CodeBusy {
		t.Fatalf("a corrupt file is not a busy cache: %v", err)
	}
	if !strings.Contains(err.Error(), "unreadable") {
		t.Fatalf("err = %v, want the real cause", err)
	}
}

func TestDefaultPathFollowsXDGWithAndWithoutHome(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "/tmp/xdg-cache")
	t.Setenv("HOME", "")
	if got, want := DefaultPath("work"), "/tmp/xdg-cache/jmmail/work.db"; got != want {
		t.Fatalf("with XDG only, got %q want %q", got, want)
	}

	t.Setenv("XDG_CACHE_HOME", "")
	if got, want := DefaultPath("work"), filepath.Join("jmmail", "work.db"); got != want {
		t.Fatalf("without HOME and XDG, got %q want %q", got, want)
	}
}

func TestSetBodyMIMEAtomic(t *testing.T) {
	ctx := t.Context()
	store, w := newCache(t)
	msg := sampleMessage("42", "Inbox")
	msg.BodyText, msg.MIME = "original", []byte("original MIME")
	id, err := w.UpsertMessage(ctx, msg)
	if err != nil {
		t.Fatal(err)
	}
	msg.ShortID = id
	read := func() Message {
		t.Helper()
		got, err := store.Message(ctx, msg.Folder, msg.ServerID)
		if err != nil || got == nil {
			t.Fatalf("missing message: %v", err)
		}
		return *got
	}
	original := read()
	msg.BodyText, msg.MIME, msg.Converted = "complete\nbody", []byte("new MIME"), true
	if _, err := w.DB.Exec(`CREATE TRIGGER reject_mime BEFORE UPDATE OF mime ON messages
		BEGIN SELECT RAISE(ABORT, 'rejected MIME'); END`); err != nil {
		t.Fatal(err)
	}
	if err := w.SetBodyMIME(ctx, msg, 0); err == nil || !strings.Contains(err.Error(), "rejected MIME") {
		t.Fatalf("expected trigger rejection, got %v", err)
	}
	if !reflect.DeepEqual(read(), original) {
		t.Fatal("partial update after SQL rejection")
	}
	if _, err := w.DB.Exec(`DROP TRIGGER reject_mime`); err != nil {
		t.Fatal(err)
	}
	if err := w.SetBodyMIME(ctx, msg, 0); err != nil {
		t.Fatal(err)
	}
	original.BodyText, original.MIME, original.Converted = msg.BodyText, msg.MIME, msg.Converted
	if !reflect.DeepEqual(read(), original) {
		t.Fatal("expected only body, conversion flag and MIME to change")
	}
	if err := w.DeleteMessage(ctx, msg.Folder, msg.ServerID); err != nil {
		t.Fatal(err)
	}
	if err := w.SetBodyMIME(ctx, msg, 0); err == nil {
		t.Fatal("missing row reported as saved")
	}
}
