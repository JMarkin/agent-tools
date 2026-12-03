package cache

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// DateLayout is the one timestamp shape every command prints and parses.
const DateLayout = "2006-01-02T15:04"

// Message is one cached header with its body, raw MIME and handle.
type Message struct {
	ShortID        string
	ServerID       string
	Folder         string
	Subject        string
	Sender         string
	Recipients     []string
	Date           time.Time
	IsRead         bool
	Size           int
	HasAttachments bool
	BodyText       string
	Converted      bool
	MIME           []byte // nil when the raw message was not cached
	SyncedAt       time.Time
	// Conversation identity captured at sync time; any of them may be empty.
	ConversationID string
	MessageID      string
	InReplyTo      string
}

// Thread is one stored message's conversation links: no body, no MIME.
// Grouping a conversation needs every row, so it must not carry payload bytes.
type Thread struct {
	ShortID        string
	Folder         string
	Subject        string
	Sender         string
	Date           time.Time
	ConversationID string
	MessageID      string
	InReplyTo      string
}

// ListFilter narrows a listing; zero values mean "no restriction".
type ListFilter struct {
	Folder     string
	UnreadOnly bool
	From       string
	Since      time.Time
	Until      time.Time
	Limit      int
}

const messageColumns = `short_id, id, folder, subject, sender, recipients_json, date,` +
	` is_read, size, has_attachments, body_text, converted, mime, synced_at,` +
	` conversation_id, message_id, in_reply_to`

// Message returns one cached header, or nil when it is absent.
func (c *Cache) Message(ctx context.Context, folder, serverID string) (*Message, error) {
	row := c.DB.QueryRowContext(ctx,
		`SELECT `+messageColumns+` FROM messages WHERE folder = ? AND id = ?`, folder, serverID)
	msg, err := scanMessage(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read message: %w", err)
	}
	return msg, nil
}

// MessagesByShortID resolves a handle or a unique prefix, exact matches first.
func (c *Cache) MessagesByShortID(ctx context.Context, prefix string) ([]Message, error) {
	if prefix == "" {
		return nil, nil
	}
	rows, err := c.DB.QueryContext(ctx,
		`SELECT `+messageColumns+` FROM messages WHERE short_id LIKE ? `+
			`ORDER BY CASE WHEN short_id = ? THEN 0 ELSE 1 END, date DESC`,
		escapeLike(prefix)+"%", prefix)
	if err != nil {
		return nil, fmt.Errorf("resolve short id: %w", err)
	}
	return scanMessages(rows)
}

// List renders filter rows newest first.
func (c *Cache) List(ctx context.Context, f ListFilter) ([]Message, error) {
	var where []string
	var args []any
	if f.Folder != "" {
		where = append(where, "folder = ?")
		args = append(args, f.Folder)
	}
	if f.UnreadOnly {
		where = append(where, "is_read = 0")
	}
	if f.From != "" {
		where = append(where, "lower(sender) LIKE ?")
		args = append(args, "%"+strings.ToLower(f.From)+"%")
	}
	if !f.Since.IsZero() {
		where = append(where, "date >= ?")
		args = append(args, formatDate(f.Since))
	}
	if !f.Until.IsZero() {
		where = append(where, "date <= ?")
		args = append(args, formatDate(f.Until))
	}
	query := `SELECT ` + messageColumns + ` FROM messages`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ") // #nosec G202 — clauses are literals, values are bound
	}
	query += " ORDER BY date DESC, rowid DESC"
	if f.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, f.Limit)
	}
	rows, err := c.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	return scanMessages(rows)
}

// MIME returns the cached raw message, or nil when it was never stored.
func (c *Cache) MIME(ctx context.Context, folder, serverID string) ([]byte, error) {
	var raw []byte
	err := c.DB.QueryRowContext(ctx,
		`SELECT mime FROM messages WHERE folder = ? AND id = ?`, folder, serverID).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read mime: %w", err)
	}
	return raw, nil
}

// CountMessages counts the headers cached for a folder.
func (c *Cache) CountMessages(ctx context.Context, folder string) (int, error) {
	var count int
	if err := c.DB.QueryRowContext(ctx,
		`SELECT count(*) FROM messages WHERE folder = ?`, folder).Scan(&count); err != nil {
		return 0, fmt.Errorf("count messages: %w", err)
	}
	return count, nil
}

// Threads returns every cached message's conversation links, in output order.
func (c *Cache) Threads(ctx context.Context) ([]Thread, error) {
	rows, err := c.DB.QueryContext(ctx, `SELECT short_id, folder, subject, sender, date,
		conversation_id, message_id, in_reply_to FROM messages ORDER BY date, folder, short_id`)
	if err != nil {
		return nil, fmt.Errorf("list conversation links: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Thread
	for rows.Next() {
		var (
			thread                             Thread
			date                               string
			conversationID, messageID, replyTo sql.NullString
		)
		if err := rows.Scan(&thread.ShortID, &thread.Folder, &thread.Subject, &thread.Sender, &date,
			&conversationID, &messageID, &replyTo); err != nil {
			return nil, fmt.Errorf("scan conversation links: %w", err)
		}
		thread.Date = parseDate(date)
		thread.ConversationID, thread.MessageID, thread.InReplyTo =
			conversationID.String, messageID.String, replyTo.String
		out = append(out, thread)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("scan conversation links: %w", err)
	}
	return out, nil
}

func scanMessages(rows *sql.Rows) ([]Message, error) {
	defer func() { _ = rows.Close() }()
	var out []Message
	for rows.Next() {
		msg, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *msg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("scan messages: %w", err)
	}
	return out, nil
}

type scanner interface{ Scan(dest ...any) error }

func scanMessage(s scanner) (*Message, error) {
	var (
		msg                                Message
		recipients, date, syncedAt         string
		body                               sql.NullString
		conversationID, messageID, replyTo sql.NullString
	)
	err := s.Scan(&msg.ShortID, &msg.ServerID, &msg.Folder, &msg.Subject, &msg.Sender, &recipients,
		&date, &msg.IsRead, &msg.Size, &msg.HasAttachments, &body, &msg.Converted, &msg.MIME, &syncedAt,
		&conversationID, &messageID, &replyTo)
	if err != nil {
		return nil, err
	}
	msg.BodyText = body.String
	msg.ConversationID = conversationID.String
	msg.MessageID = messageID.String
	msg.InReplyTo = replyTo.String
	if err := json.Unmarshal([]byte(recipients), &msg.Recipients); err != nil {
		msg.Recipients = nil
	}
	msg.Date = parseDate(date)
	msg.SyncedAt = parseRFC3339(syncedAt)
	return &msg, nil
}

// formatDate is UTC minute precision: the contract timestamp, day-stable.
func formatDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(DateLayout)
}

func formatRFC3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func parseDate(raw string) time.Time {
	for _, layout := range []string{DateLayout, time.RFC3339} {
		if stamp, err := time.Parse(layout, raw); err == nil {
			return stamp.UTC()
		}
	}
	return time.Time{}
}

func parseRFC3339(raw string) time.Time {
	stamp, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}
	}
	return stamp.UTC()
}

func nullText(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func escapeLike(value string) string {
	return strings.NewReplacer(`%`, `\%`, `_`, `\_`).Replace(value)
}
