package cache

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"modernc.org/sqlite"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
)

// Writer is the only handle that may change the cache. It owns the cache lock
// for its whole lifetime and embeds the read API, because a write session also
// reads the rows it is about to change.
type Writer struct {
	*Cache
	Rebuilt bool // the schema version changed, so the file was recreated
	lock    *Lock
}

// OpenWriter takes the exclusive cache lock, rebuilds a stale cache, applies the
// schema and stamps the version. Release it with Close.
func OpenWriter(ctx context.Context, path string, timeout time.Duration) (*Writer, error) {
	return openWriter(ctx, path, timeout, true)
}

// openWriter is OpenWriter with the rebuild made optional: a write on behalf of
// a read must never drop the cache another command is answering from.
func openWriter(ctx context.Context, path string, timeout time.Duration, rebuild bool) (*Writer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create cache dir: %w", err)
	}
	lock, err := lockFile(path, timeout)
	if err != nil {
		return nil, err
	}
	stale, err := probeStale(ctx, path, timeout)
	if err != nil {
		_ = lock.Unlock()
		return nil, err
	}
	if stale {
		if err := dropStaleCache(path, rebuild); err != nil {
			_ = lock.Unlock()
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", writeDSN(path, timeout))
	if err != nil {
		_ = lock.Unlock()
		return nil, fmt.Errorf("open cache: %w", err)
	}
	db.SetMaxOpenConns(1)
	writer := &Writer{
		Cache:   &Cache{DB: db, Path: path, AttachmentsPath: attachmentsPath(path)},
		Rebuilt: stale,
		lock:    lock,
	}
	if _, err := db.ExecContext(ctx, schema); err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("migrate cache: %w", err)
	}
	if err := writer.Stamp(); err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("stamp cache: %w", err)
	}
	return writer, nil
}

// Close frees the database and the lock; the lock is released after a failure too.
func (w *Writer) Close() error {
	err := w.DB.Close()
	if unlockErr := w.lock.Unlock(); err == nil {
		err = unlockErr
	}
	return err
}

// WithWrite runs one short write session; a busy cache returns errs.Busy and the
// caller reports a note instead of failing the command.
func (c *Cache) WithWrite(ctx context.Context, timeout time.Duration, fn func(*Writer) error) error {
	writer, err := openWriter(ctx, c.Path, timeout, false)
	if err != nil {
		return err
	}
	defer func() { _ = writer.Close() }()
	return fn(writer)
}

// probeStale reports whether the stored schema version differs. It never
// deletes: a probe that cannot complete means a busy cache, not a stale one.
func probeStale(ctx context.Context, path string, busy time.Duration) (bool, error) {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return false, nil // nothing to age: the schema runs on an empty file
		}
		return false, fmt.Errorf("probe cache: %w", err)
	}
	db, err := sql.Open("sqlite", writeDSN(path, busy))
	if err != nil {
		return false, fmt.Errorf("probe cache: %w", err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	var tables int
	err = db.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'meta'`).Scan(&tables)
	if err != nil {
		return false, probeError(err, path)
	}
	if tables == 0 {
		return true, nil // a file without our tables carries no version
	}
	var version string
	err = db.QueryRowContext(ctx,
		`SELECT coalesce((SELECT value FROM meta WHERE key = 'schema_version'), '')`).Scan(&version)
	if err != nil {
		return false, probeError(err, path)
	}
	return version != strconv.Itoa(SchemaVersion), nil
}

// probeError names the real cause: the lock is already ours, so a failure is
// contention with a stale binary or a damaged file, never "busy" by default.
func probeError(err error, path string) error {
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		code := sqliteErr.Code()
		if code == 5 || code == 6 { // SQLITE_BUSY, SQLITE_LOCKED
			return errs.Busy("cache busy: version probe failed")
		}
	}
	return fmt.Errorf("cache unreadable: %s", path)
}

// dropStaleCache refuses the rebuild when only a read-side write asked for it.
func dropStaleCache(path string, rebuild bool) error {
	if !rebuild {
		return fmt.Errorf("cache schema changed: run jmmail sync")
	}
	return removeCacheFiles(path)
}

// removeCacheFiles drops the database and its WAL side files; the lock is held.
func removeCacheFiles(path string) error {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("drop stale cache: %w", err)
		}
	}
	return nil
}

// Stamp records the schema version; a write session runs it once per open.
func (w *Writer) Stamp() error {
	_, err := w.DB.Exec(
		"INSERT INTO meta (key, value) VALUES ('schema_version', ?) "+
			"ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		strconv.Itoa(SchemaVersion),
	)
	if err != nil {
		return fmt.Errorf("stamp schema version: %w", err)
	}
	return nil
}

// SetMeta writes a meta value.
func (w *Writer) SetMeta(key, value string) error {
	_, err := w.DB.Exec(
		"INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		key, value,
	)
	if err != nil {
		return fmt.Errorf("set meta %q: %w", key, err)
	}
	return nil
}

// UpsertMessage writes a header. The stored short id survives a resync: agents
// quote it, so it may not change while the message exists.
func (w *Writer) UpsertMessage(ctx context.Context, m Message) (string, error) {
	recipients, err := json.Marshal(nonNil(m.Recipients))
	if err != nil {
		return "", fmt.Errorf("encode recipients: %w", err)
	}
	stamp := m.SyncedAt
	if stamp.IsZero() {
		stamp = time.Now()
	}
	args := []any{
		m.Folder, m.ServerID, m.Subject, m.Sender, string(recipients), formatDate(m.Date),
		m.IsRead, m.Size, m.HasAttachments, nullText(m.BodyText), m.Converted, m.MIME, formatRFC3339(stamp),
	}
	for salt := 0; salt < 8; salt++ {
		query := upsertMessageSQL
		bind := append([]any{ShortIDSalted(m.Folder, m.ServerID, salt)}, args...)
		var shortID string
		err := w.DB.QueryRowContext(ctx, query, bind...).Scan(&shortID)
		if err == nil {
			return shortID, nil
		}
		if !isShortIDCollision(err) {
			return "", fmt.Errorf("upsert message: %w", err)
		}
	}
	return "", fmt.Errorf("allocshort id for %s/%s: too many collisions", m.Folder, m.ServerID)
}

// An empty body in a later sync must not erase a cached one.
const upsertMessageSQL = `
INSERT INTO messages (short_id, folder, id, subject, sender, recipients_json, date,
  is_read, size, has_attachments, body_text, converted, mime, synced_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id, folder) DO UPDATE SET
  subject = excluded.subject,
  sender = excluded.sender,
  recipients_json = excluded.recipients_json,
  date = excluded.date,
  is_read = excluded.is_read,
  size = excluded.size,
  has_attachments = excluded.has_attachments,
  body_text = COALESCE(NULLIF(excluded.body_text, ''), messages.body_text),
  converted = CASE WHEN excluded.body_text IS NULL OR excluded.body_text = ''
                   THEN messages.converted ELSE excluded.converted END,
  mime = COALESCE(excluded.mime, messages.mime),
  synced_at = excluded.synced_at
RETURNING short_id`

func isShortIDCollision(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: messages.short_id")
}

// SetBody stores a fetched body; the conversion flag travels with it.
func (w *Writer) SetBody(ctx context.Context, folder, serverID, body string, converted bool) error {
	_, err := w.DB.ExecContext(ctx,
		`UPDATE messages SET body_text = ?, converted = ? WHERE folder = ? AND id = ?`,
		body, converted, folder, serverID)
	if err != nil {
		return fmt.Errorf("store body: %w", err)
	}
	return nil
}

// SetMIME stores the raw message so attachments work offline.
func (w *Writer) SetMIME(ctx context.Context, folder, serverID string, raw []byte) error {
	_, err := w.DB.ExecContext(ctx,
		`UPDATE messages SET mime = ? WHERE folder = ? AND id = ?`, raw, folder, serverID)
	if err != nil {
		return fmt.Errorf("store mime: %w", err)
	}
	return nil
}

// DeleteMessage drops one header; a full resync uses it for mail gone from the server.
func (w *Writer) DeleteMessage(ctx context.Context, folder, serverID string) error {
	_, err := w.DB.ExecContext(ctx, `DELETE FROM messages WHERE folder = ? AND id = ?`, folder, serverID)
	if err != nil {
		return fmt.Errorf("delete message: %w", err)
	}
	return nil
}

// PutAttachment upserts metadata; the payload arrives separately with SavePayload.
func (w *Writer) PutAttachment(ctx context.Context, a Attachment) error {
	_, err := w.DB.ExecContext(ctx,
		`INSERT INTO attachments (message_id, file_name, content_type, size, digest, kind)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT(message_id, file_name) DO UPDATE SET
		   content_type = excluded.content_type, size = excluded.size,
		   digest = COALESCE(excluded.digest, attachments.digest),
		   kind = COALESCE(excluded.kind, attachments.kind)`,
		a.MessageID, a.FileName, a.ContentType, a.Size, nullText(a.Digest), nullText(a.Kind))
	if err != nil {
		return fmt.Errorf("save attachment: %w", err)
	}
	return nil
}

// SavePayload stores bytes under their digest so a second fetch is free.
func (w *Writer) SavePayload(data []byte) (digest, path string, err error) {
	sum := sha256.Sum256(data)
	digest = hex.EncodeToString(sum[:])
	path = payloadPath(w.AttachmentsPath, digest)
	if _, statErr := os.Stat(path); statErr == nil {
		return digest, path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return "", "", fmt.Errorf("create payload dir: %w", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", "", fmt.Errorf("write payload: %w", err)
	}
	return digest, path, nil
}

// SaveFolder records the sync position; counters follow from the messages table.
func (w *Writer) SaveFolder(ctx context.Context, state FolderState) error {
	raw, err := json.Marshal(markerJSON{
		LastSync:    formatRFC3339(state.Marker.LastSync),
		UIDValidity: state.Marker.UIDValidity,
		UIDNext:     state.Marker.UIDNext,
		ModSeq:      state.Marker.ModSeq,
	})
	if err != nil {
		return fmt.Errorf("encode marker: %w", err)
	}
	_, err = w.DB.ExecContext(ctx,
		`INSERT INTO folders (folder, marker_json, full_sync_done) VALUES (?, ?, ?)
		 ON CONFLICT(folder) DO UPDATE SET marker_json = excluded.marker_json,
		   full_sync_done = excluded.full_sync_done`,
		state.Name, string(raw), state.FullSyncDone)
	if err != nil {
		return fmt.Errorf("save folder: %w", err)
	}
	return nil
}

// DropFolder forgets a folder and its mail after a server-side identity change.
func (w *Writer) DropFolder(ctx context.Context, name string) error {
	if _, err := w.DB.ExecContext(ctx, `DELETE FROM messages WHERE folder = ?`, name); err != nil {
		return fmt.Errorf("drop folder messages: %w", err)
	}
	if _, err := w.DB.ExecContext(ctx, `DELETE FROM folders WHERE folder = ?`, name); err != nil {
		return fmt.Errorf("drop folder: %w", err)
	}
	return nil
}
