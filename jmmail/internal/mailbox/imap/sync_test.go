package imap

import (
	"testing"

	imapv2 "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// TestSummariesCaptureEnvelopeIDs pins the thread identity a sync captures:
// the envelope message id and the first in-reply-to entry.
func TestSummariesCaptureEnvelopeIDs(t *testing.T) {
	rows := summaries("Inbox", []*imapclient.FetchMessageBuffer{{
		UID: 7,
		Envelope: &imapv2.Envelope{
			MessageID: "<b@example.com>",
			InReplyTo: []string{"<a@example.com>", "<older@example.com>"},
		},
	}})
	if len(rows) != 1 {
		t.Fatalf("rows = %d", len(rows))
	}
	if rows[0].MessageID != "<b@example.com>" {
		t.Fatalf("message id = %q", rows[0].MessageID)
	}
	if rows[0].InReplyTo != "<a@example.com>" {
		t.Fatalf("in reply to = %q, want the first entry only", rows[0].InReplyTo)
	}
	if rows[0].ConversationID != "" {
		t.Fatalf("imap has no conversation id, got %q", rows[0].ConversationID)
	}
}

// TestSummariesTolerateAbsentEnvelopeIDs keeps a message without an envelope or
// without the id headers cacheable.
func TestSummariesTolerateAbsentEnvelopeIDs(t *testing.T) {
	rows := summaries("Inbox", []*imapclient.FetchMessageBuffer{
		{UID: 8, Envelope: &imapv2.Envelope{}},
		{UID: 9},
	})
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	for _, row := range rows {
		if row.MessageID != "" || row.InReplyTo != "" || row.ConversationID != "" {
			t.Fatalf("row %s carries ids it was never given: %+v", row.ServerID, row)
		}
	}
}
