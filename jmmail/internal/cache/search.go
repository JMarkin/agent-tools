package cache

import (
	"context"
	"fmt"
	"strings"
)

// SearchFilter is one full-text query over the cached headers and bodies.
type SearchFilter struct {
	Query  string
	Field  string // any|subject|sender|body
	Folder string
	Limit  int
}

// Search returns the best-ranked matches first, never hiding a message whose
// body is outside the cached window: an FTS match on headers alone still counts.
func (c *Cache) Search(ctx context.Context, f SearchFilter) ([]Message, error) {
	match, err := ftsMatch(f.Query, f.Field)
	if err != nil {
		return nil, err
	}
	query := `SELECT m.short_id, m.id, m.folder, m.subject, m.sender, m.recipients_json, m.date,
		m.is_read, m.size, m.has_attachments, m.body_text, m.converted, m.mime, m.synced_at,
		m.conversation_id, m.message_id, m.in_reply_to
		FROM messages_fts JOIN messages m ON m.rowid = messages_fts.rowid
		WHERE messages_fts MATCH ?`
	params := []any{match}
	if f.Folder != "" {
		query += " AND m.folder = ?"
		params = append(params, f.Folder)
	}
	query += " ORDER BY messages_fts.rank"
	if f.Limit > 0 {
		query += " LIMIT ?"
		params = append(params, f.Limit)
	}
	rows, err := c.DB.QueryContext(ctx, query, params...)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	return scanMessages(rows)
}

// ftsMatch turns a phrase into a query FTS5 cannot misread as operators:
// every term is double-quoted, which also keeps a stray quote from failing.
func ftsMatch(query, field string) (string, error) {
	terms := strings.Fields(query)
	if len(terms) == 0 {
		return "", fmt.Errorf("empty search query")
	}
	quoted := make([]string, 0, len(terms))
	for _, term := range terms {
		quoted = append(quoted, `"`+strings.ReplaceAll(term, `"`, `""`)+`"`)
	}
	expression := strings.Join(quoted, " ")
	switch field {
	case "", "any":
		return expression, nil
	case "subject", "sender", "body":
		column := field
		if field == "body" {
			column = "body_text"
		}
		return "{" + column + "} : " + expression, nil
	default:
		return "", fmt.Errorf("unknown search field %q", field)
	}
}
