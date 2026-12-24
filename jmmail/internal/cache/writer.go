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
	"git.jmarkin.ru/jmarkin/agent-tools/lib/sqlcache"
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
	// The lock is ours, so the upgrade can run before any query sees the schema.
	if err := upgradeHeld(ctx, path, timeout); err != nil {
		_ = lock.Unlock()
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
	db, err := sql.Open("sqlite", sqlcache.WriteDSN(path, timeout, true))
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
	if err := writer.Stamp(ctx); err != nil {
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

// migrations is the statement list that takes one stored version to the next.
// Var, not const, so a test can inject a failing step and prove the rollback.
var migrations = map[int][]string{
	// A version-1 file shares the version-2 messages layout: only the columns the
	// 2 -> 3 step adds are missing, and one transaction adds them for both.
	1: nil,
	2: {
		`ALTER TABLE messages ADD COLUMN conversation_id TEXT`,
		`ALTER TABLE messages ADD COLUMN message_id TEXT`,
		`ALTER TABLE messages ADD COLUMN in_reply_to TEXT`,
	},
}

// requiredBaseColumns are the messages columns every pre-conversation binary
// wrote; adding to a table without them would leave a cache the reader cannot
// query, so such a file is reported instead of upgraded.
var requiredBaseColumns = []string{
	"short_id", "id", "folder", "subject", "sender", "recipients_json", "date",
	"is_read", "size", "has_attachments", "body_text", "converted", "mime", "synced_at",
}

// upgradeFile upgrades an older cache in place under the writer's lock. A current
// file is read once and left byte-identical.
func upgradeFile(ctx context.Context, path string, busy time.Duration) error {
	from, err := storedVersion(ctx, path, busy)
	if err != nil || from == 0 || from == SchemaVersion {
		return err
	}
	if from > SchemaVersion {
		return newerCache(from)
	}
	lock, err := lockFile(path, busy)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Unlock() }()
	return upgradeHeld(ctx, path, busy) // re-reads under the lock: another process may have won
}

// upgradeHeld applies the upgrade while the caller holds the cache lock.
func upgradeHeld(ctx context.Context, path string, busy time.Duration) error {
	from, err := storedVersion(ctx, path, busy)
	if err != nil || from == 0 || from == SchemaVersion {
		return err
	}
	if from > SchemaVersion {
		return newerCache(from)
	}
	db, err := sql.Open("sqlite", sqlcache.WriteDSN(path, busy, true))
	if err != nil {
		return fmt.Errorf("open cache for upgrade: %w", err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	if err := applyMigrations(ctx, db, from); err != nil {
		return errs.Config("cache upgrade failed: %v", err)
	}
	return nil
}

// applyMigrations runs every step to SchemaVersion in one transaction, so a
// failure stores neither a column nor a new version and the next start retries.
func applyMigrations(ctx context.Context, db *sql.DB, from int) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin upgrade: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // a committed transaction ignores this
	if err := checkBaseLayout(ctx, tx, from); err != nil {
		return err
	}
	for version := from; version < SchemaVersion; version++ {
		steps, ok := migrations[version]
		if !ok {
			return fmt.Errorf("no migration from version %d", version)
		}
		for _, step := range steps {
			if _, err := tx.ExecContext(ctx, step); err != nil {
				return fmt.Errorf("migrate to version %d: %w", version+1, err)
			}
		}
	}
	if err := stampTx(ctx, tx); err != nil {
		return err
	}
	if err := markUpgraded(ctx, tx, from); err != nil {
		return err
	}
	return tx.Commit()
}

// checkBaseLayout refuses a pre-conversation file this binary cannot upgrade, so
// its rows stay on disk instead of a rebuild dropping them without a word.
func checkBaseLayout(ctx context.Context, tx *sql.Tx, from int) error {
	if from >= 2 { // a version-2 file was written by a binary this one understands
		return nil
	}
	missing, err := missingBaseColumns(ctx, tx)
	if err != nil {
		return err
	}
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("version %d cache is not upgradable, it lacks %s: move it aside and run jmmail sync",
		from, strings.Join(missing, ", "))
}

// missingBaseColumns lists the base columns a pre-conversation file has not got.
func missingBaseColumns(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT name FROM pragma_table_info('messages')`)
	if err != nil {
		return nil, fmt.Errorf("read cache layout: %w", err)
	}
	defer func() { _ = rows.Close() }()
	present := make(map[string]bool, len(requiredBaseColumns))
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("read cache layout: %w", err)
		}
		present[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read cache layout: %w", err)
	}
	missing := make([]string, 0, len(requiredBaseColumns))
	for _, column := range requiredBaseColumns {
		if !present[column] {
			missing = append(missing, column)
		}
	}
	return missing, nil
}

func stampTx(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO meta(key, value) VALUES('schema_version', ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, strconv.Itoa(SchemaVersion)); err != nil {
		return fmt.Errorf("stamp schema version: %w", err)
	}
	return nil
}

func markUpgraded(ctx context.Context, tx *sql.Tx, from int) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO meta(key, value) VALUES(?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		MetaUpgraded, strconv.Itoa(from)+"->"+strconv.Itoa(SchemaVersion))
	if err != nil {
		return fmt.Errorf("stamp upgrade marker: %w", err)
	}
	return nil
}

// storedVersion reads the stamped version without writing anything; 0 is a file
// with no stamp yet (or none at all), which stays on the rebuild policy.
func storedVersion(ctx context.Context, path string, busy time.Duration) (int, error) {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("probe cache: %w", err)
	}
	db, err := sql.Open("sqlite", sqlcache.ReadDSN(path, busy))
	if err != nil {
		return 0, fmt.Errorf("probe cache: %w", err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	raw, err := sqlcache.SchemaVersion(ctx, db)
	if errors.Is(err, sqlcache.ErrNoMeta) {
		return 0, nil
	}
	if err != nil {
		return 0, probeError(err, path)
	}
	version, err := strconv.Atoi(raw)
	if err != nil {
		return 0, nil
	}
	return version, nil
}

// newerCache refuses a file this binary cannot understand, and never deletes it.
func newerCache(from int) error {
	return errs.Config("cache schema version %d is newer than this jmmail supports (%d): upgrade jmmail",
		from, SchemaVersion)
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
	db, err := sql.Open("sqlite", sqlcache.WriteDSN(path, busy, true))
	if err != nil {
		return false, fmt.Errorf("probe cache: %w", err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	version, err := sqlcache.SchemaVersion(ctx, db)
	if errors.Is(err, sqlcache.ErrNoMeta) {
		return true, nil // nothing stamped yet: rebuild
	}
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
	if err := sqlcache.RemoveFiles(path); err != nil {
		return fmt.Errorf("drop stale cache: %w", err)
	}
	return nil
}

// Stamp records the schema version; a write session runs it once per open.
func (w *Writer) Stamp(ctx context.Context) error {
	if err := sqlcache.StampVersion(ctx, w.DB, SchemaVersion); err != nil {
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
		nullText(m.ConversationID), nullText(m.MessageID), nullText(m.InReplyTo),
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

// An empty body in a later sync must not erase a cached one; the same holds for
// the conversation ids a provider may omit on an incremental pass.
const upsertMessageSQL = `
INSERT INTO messages (short_id, folder, id, subject, sender, recipients_json, date,
  is_read, size, has_attachments, body_text, converted, mime, synced_at,
  conversation_id, message_id, in_reply_to)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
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
  synced_at = excluded.synced_at,
  conversation_id = COALESCE(NULLIF(excluded.conversation_id, ''), messages.conversation_id),
  message_id = COALESCE(NULLIF(excluded.message_id, ''), messages.message_id),
  in_reply_to = COALESCE(NULLIF(excluded.in_reply_to, ''), messages.in_reply_to)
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

// SetBodyMIME rejects reused IMAP UIDs if a sync replaced the folder during the fetch.
func (w *Writer) SetBodyMIME(ctx context.Context, msg Message, uidValidity uint32) error {
	result, err := w.DB.ExecContext(ctx, `UPDATE messages SET body_text = ?, converted = ?, mime = ?
		WHERE folder = ? AND id = ? AND short_id = ? AND COALESCE(
		  (SELECT json_extract(marker_json, '$.uid_validity') FROM folders WHERE folder = messages.folder), 0) = ?`,
		msg.BodyText, msg.Converted, msg.MIME, msg.Folder, msg.ServerID, msg.ShortID, uidValidity)
	if err != nil {
		return fmt.Errorf("store body and mime: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check body update: %w", err)
	}
	if n != 1 {
		return errors.New("message or folder changed during fetch")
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

// ClearFolder drops a folder's cached mail but keeps its sync position.
//
// shortcut: attachments are keyed by server id alone, so clearing one folder can
// drop metadata a sibling folder shares; widen that key when a mailbox syncs both.
func (w *Writer) ClearFolder(ctx context.Context, name string) error {
	if _, err := w.DB.ExecContext(ctx,
		`DELETE FROM attachments WHERE message_id IN (SELECT id FROM messages WHERE folder = ?)`,
		name); err != nil {
		return fmt.Errorf("clear folder attachments: %w", err)
	}
	if _, err := w.DB.ExecContext(ctx, `DELETE FROM messages WHERE folder = ?`, name); err != nil {
		return fmt.Errorf("clear folder messages: %w", err)
	}
	return nil
}

// DropFolder forgets a folder and its mail after a server-side identity change.
func (w *Writer) DropFolder(ctx context.Context, name string) error {
	if err := w.ClearFolder(ctx, name); err != nil {
		return err
	}
	if _, err := w.DB.ExecContext(ctx, `DELETE FROM folders WHERE folder = ?`, name); err != nil {
		return fmt.Errorf("drop folder: %w", err)
	}
	return nil
}
