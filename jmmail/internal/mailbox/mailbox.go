// Package mailbox defines the backend contract shared by EWS and IMAP.
package mailbox

import (
	"context"
	"time"
)

// Folder is one mail folder and its cached counters.
type Folder struct {
	Name   string
	Unread int
	Total  int
}

// Marker is the opaque per-folder sync position: last sync time for EWS,
// UIDVALIDITY/UIDNEXT/MODSEQ for IMAP.
type Marker struct {
	LastSync    time.Time
	UIDValidity uint32
	UIDNext     uint32
	ModSeq      uint64
}

// Summary is one message header as it lands in the cache.
type Summary struct {
	ServerID       string
	Folder         string
	Subject        string
	Sender         string
	Recipients     []string
	Date           time.Time
	IsRead         bool
	Size           int
	HasAttachments bool
	// Conversation identity; a provider that has none leaves them empty.
	ConversationID string
	MessageID      string
	InReplyTo      string
}

// Backend is the read-only surface both protocols implement.
type Backend interface {
	// Folders lists the mailboxes the account can read.
	Folders(ctx context.Context) ([]Folder, error)
	// Sync returns headers changed since marker.
	Sync(ctx context.Context, folder string, marker Marker) ([]Summary, error)
	// FetchMIME returns one message as RFC822 bytes.
	FetchMIME(ctx context.Context, folder, serverID string) ([]byte, error)
}

// MarkerReporter is implemented by backends whose sync position cannot be
// derived from the summaries (IMAP identity fields, EWS server clock).
type MarkerReporter interface {
	// Marker returns the position the last Sync reached for folder.
	Marker(folder string) (Marker, bool)
}
