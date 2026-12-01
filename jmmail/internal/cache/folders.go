package cache

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
)

// FolderState is one folder's sync position plus its cached counters.
type FolderState struct {
	Name         string
	Marker       mailbox.Marker
	FullSyncDone bool
	Unread       int
	Total        int
}

// markerJSON is the on-disk marker shape; absent fields mean "unknown".
type markerJSON struct {
	LastSync    string `json:"last_sync,omitempty"`
	UIDValidity uint32 `json:"uid_validity,omitempty"`
	UIDNext     uint32 `json:"uid_next,omitempty"`
	ModSeq      uint64 `json:"modseq,omitempty"`
}

// Folder reads one folder state; the bool reports presence.
func (c *Cache) Folder(ctx context.Context, name string) (FolderState, bool, error) {
	state := FolderState{Name: name}
	var raw sql.NullString
	err := c.DB.QueryRowContext(ctx,
		`SELECT marker_json, full_sync_done FROM folders WHERE folder = ?`, name).
		Scan(&raw, &state.FullSyncDone)
	if err == sql.ErrNoRows {
		return state, false, nil
	}
	if err != nil {
		return state, false, fmt.Errorf("read folder: %w", err)
	}
	state.Marker = decodeMarker(raw.String)
	if err := c.fillCounts(ctx, &state); err != nil {
		return state, false, err
	}
	return state, true, nil
}

// Folders lists cached folders with counters, ordered by name.
func (c *Cache) Folders(ctx context.Context) ([]FolderState, error) {
	rows, err := c.DB.QueryContext(ctx,
		`SELECT folder, marker_json, full_sync_done FROM folders ORDER BY folder`)
	if err != nil {
		return nil, fmt.Errorf("list folders: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []FolderState
	for rows.Next() {
		var (
			state FolderState
			raw   sql.NullString
		)
		if err := rows.Scan(&state.Name, &raw, &state.FullSyncDone); err != nil {
			return nil, fmt.Errorf("scan folder: %w", err)
		}
		state.Marker = decodeMarker(raw.String)
		out = append(out, state)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("scan folders: %w", err)
	}
	// Counters need a second query and the pool holds one connection: close first.
	_ = rows.Close()
	for i := range out {
		if err := c.fillCounts(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// LastSync is the newest synced_at across all folders, zero when empty.
func (c *Cache) LastSync(ctx context.Context) (time.Time, error) {
	var raw sql.NullString
	if err := c.DB.QueryRowContext(ctx, `SELECT max(synced_at) FROM messages`).Scan(&raw); err != nil {
		return time.Time{}, fmt.Errorf("read last sync: %w", err)
	}
	return parseRFC3339(raw.String), nil
}

func (c *Cache) fillCounts(ctx context.Context, state *FolderState) error {
	return c.DB.QueryRowContext(ctx,
		`SELECT count(*), coalesce(sum(CASE WHEN is_read = 0 THEN 1 ELSE 0 END), 0)
		 FROM messages WHERE folder = ?`, state.Name).Scan(&state.Total, &state.Unread)
}

// decodeMarker never fails: an unreadable marker means "no position known",
// which costs one full sync instead of breaking the command.
func decodeMarker(raw string) mailbox.Marker {
	var decoded markerJSON
	if raw == "" || json.Unmarshal([]byte(raw), &decoded) != nil {
		return mailbox.Marker{}
	}
	return mailbox.Marker{
		LastSync:    parseRFC3339(decoded.LastSync),
		UIDValidity: decoded.UIDValidity,
		UIDNext:     decoded.UIDNext,
		ModSeq:      decoded.ModSeq,
	}
}

// SortedNames returns the cached folder names, for stable stderr notes.
func SortedNames(states []FolderState) []string {
	names := make([]string, 0, len(states))
	for _, state := range states {
		names = append(names, state.Name)
	}
	sort.Strings(names)
	return names
}
