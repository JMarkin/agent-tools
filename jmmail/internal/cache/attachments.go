package cache

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
)

// Attachment is one part's metadata plus the cached payload path when known.
type Attachment struct {
	MessageID   string
	FileName    string
	ContentType string
	Size        int
	Digest      string
	Kind        string
	PayloadPath string
}

// Attachment reads one part's metadata; nil when it was never cached.
func (c *Cache) Attachment(ctx context.Context, messageID, fileName string) (*Attachment, error) {
	row := c.DB.QueryRowContext(ctx,
		`SELECT message_id, file_name, content_type, size, digest, kind
		 FROM attachments WHERE message_id = ? AND file_name = ?`, messageID, fileName)
	found, err := scanAttachment(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read attachment: %w", err)
	}
	return found, nil
}

// Attachments lists a message's parts in file-name order.
func (c *Cache) Attachments(ctx context.Context, messageID string) ([]Attachment, error) {
	rows, err := c.DB.QueryContext(ctx,
		`SELECT message_id, file_name, content_type, size, digest, kind
		 FROM attachments WHERE message_id = ? ORDER BY file_name`, messageID)
	if err != nil {
		return nil, fmt.Errorf("list attachments: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Attachment
	for rows.Next() {
		found, err := scanAttachment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *found)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("scan attachments: %w", err)
	}
	return out, nil
}

// PayloadPath is the content-addressed location of one digest.
func (c *Cache) PayloadPath(digest string) string {
	return payloadPath(c.AttachmentsPath, digest)
}

// payloadPath is shared with Writer.SavePayload, which files the same bytes.
func payloadPath(attachmentsPath, digest string) string {
	if len(digest) < 2 {
		return ""
	}
	return filepath.Join(attachmentsPath, digest[:2], digest)
}

// Payload reads a cached payload by digest.
func (c *Cache) Payload(digest string) ([]byte, error) {
	path := c.PayloadPath(digest)
	if path == "" {
		return nil, fmt.Errorf("payload %q: empty digest", digest)
	}
	data, err := os.ReadFile(path) // #nosec G304 — digest is validated hex from our own table
	if err != nil {
		return nil, fmt.Errorf("read payload: %w", err)
	}
	return data, nil
}

func scanAttachment(s scanner) (*Attachment, error) {
	var (
		found        Attachment
		digest, kind sql.NullString
	)
	if err := s.Scan(&found.MessageID, &found.FileName, &found.ContentType,
		&found.Size, &digest, &kind); err != nil {
		return nil, err
	}
	found.Digest = digest.String
	found.Kind = kind.String
	found.PayloadPath = ""
	return &found, nil
}
