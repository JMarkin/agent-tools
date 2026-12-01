package cache

import (
	"context"
	"testing"
	"time"
)

func sampleMessage(serverID, folder string) Message {
	return Message{
		ServerID:   serverID,
		Folder:     folder,
		Subject:    "Стенд " + serverID,
		Sender:     "Ivan Petrov <ip@example.com>",
		Recipients: []string{"me@example.com"},
		Date:       time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC),
		Size:       1024,
		SyncedAt:   time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC),
	}
}

func TestUpsertMessageKeepsTheStoredHandle(t *testing.T) {
	ctx := context.Background()
	store, writer := newCache(t)
	msg := sampleMessage("1", "Inbox")

	first, err := writer.UpsertMessage(ctx, msg)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if len(first) != 7 {
		t.Fatalf("handle %q is not 7 hex chars", first)
	}
	msg.Subject = "renamed"
	second, err := writer.UpsertMessage(ctx, msg)
	if err != nil {
		t.Fatalf("resync: %v", err)
	}
	if second != first {
		t.Fatalf("resync changed the handle: %q -> %q", first, second)
	}
	stored, err := store.Message(ctx, "Inbox", "1")
	if err != nil || stored == nil {
		t.Fatalf("read back: %v", err)
	}
	if stored.Subject != "renamed" || stored.ShortID != first {
		t.Fatalf("stored = %+v", stored)
	}
}

func TestUpsertMessageKeepsCachedBody(t *testing.T) {
	ctx := context.Background()
	store, writer := newCache(t)
	if _, err := writer.UpsertMessage(ctx, sampleMessage("1", "Inbox")); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := writer.SetBody(ctx, "Inbox", "1", "тело", true); err != nil {
		t.Fatalf("body: %v", err)
	}
	if _, err := writer.UpsertMessage(ctx, sampleMessage("1", "Inbox")); err != nil {
		t.Fatalf("resync: %v", err)
	}
	stored, err := store.Message(ctx, "Inbox", "1")
	if err != nil || stored == nil {
		t.Fatalf("read back: %v", err)
	}
	if stored.BodyText != "тело" || !stored.Converted {
		t.Fatalf("body lost on resync: %+v", stored)
	}
}

func TestUpsertMessageSaltsAHandleCollision(t *testing.T) {
	ctx := context.Background()
	_, writer := newCache(t)
	if _, err := writer.UpsertMessage(ctx, sampleMessage("1", "Inbox")); err != nil {
		t.Fatalf("insert: %v", err)
	}
	taken := ShortID("Inbox", "2")
	// Force the collision a real md5-style clash would produce.
	if _, err := writer.DB.ExecContext(ctx,
		"UPDATE messages SET short_id = ? WHERE id = '1'", taken); err != nil {
		t.Fatalf("plant collision: %v", err)
	}
	got, err := writer.UpsertMessage(ctx, sampleMessage("2", "Inbox"))
	if err != nil {
		t.Fatalf("insert with collision: %v", err)
	}
	if got == taken {
		t.Fatal("collision must be resolved by rehashing")
	}
	if want := ShortIDSalted("Inbox", "2", 1); got != want {
		t.Fatalf("handle = %q, want the first salted value %q", got, want)
	}
}

func TestMessageLookupMissReturnsNil(t *testing.T) {
	store, _ := newCache(t)
	found, err := store.Message(context.Background(), "Inbox", "absent")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if found != nil {
		t.Fatalf("expected nil, got %+v", found)
	}
}

func TestMessagesByShortIDPrefersExactMatch(t *testing.T) {
	ctx := context.Background()
	store, writer := newCache(t)
	exact, err := writer.UpsertMessage(ctx, sampleMessage("1", "Inbox"))
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if _, err := writer.UpsertMessage(ctx, sampleMessage("2", "Inbox")); err != nil {
		t.Fatalf("insert: %v", err)
	}
	// A neighbor handle sharing the query prefix, planted to be deterministic.
	neighbor := exact[:4] + "zzz"
	if _, err := writer.DB.ExecContext(ctx,
		"UPDATE messages SET short_id = ? WHERE id = '2'", neighbor); err != nil {
		t.Fatalf("plant neighbor: %v", err)
	}
	matches, err := store.MessagesByShortID(ctx, exact[:4])
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("expected both handles, got %d", len(matches))
	}
	if matches[0].ShortID != exact {
		t.Fatalf("exact match must come first, got %q", matches[0].ShortID)
	}
	only, err := store.MessagesByShortID(ctx, exact)
	if err != nil || len(only) != 1 || only[0].ShortID != exact {
		t.Fatalf("full handle: %+v, %v", only, err)
	}
	if none, err := store.MessagesByShortID(ctx, ""); err != nil || len(none) != 0 {
		t.Fatalf("empty prefix: %+v, %v", none, err)
	}
}

func TestListHonoursEveryFilter(t *testing.T) {
	ctx := context.Background()
	store, writer := newCache(t)
	fresh := sampleMessage("1", "Inbox")
	fresh.Date = time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC)
	old := sampleMessage("2", "Inbox")
	old.Date = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	old.IsRead = true
	old.Sender = "hr@example.com"
	sent := sampleMessage("3", "Sent")
	for _, msg := range []Message{fresh, old, sent} {
		if _, err := writer.UpsertMessage(ctx, msg); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	cases := []struct {
		name   string
		filter ListFilter
		want   int
	}{
		{"all", ListFilter{}, 3},
		{"folder", ListFilter{Folder: "Inbox"}, 2},
		{"unread", ListFilter{UnreadOnly: true}, 2},
		{"from", ListFilter{From: "HR"}, 1},
		{"since", ListFilter{Since: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)}, 2},
		{"until", ListFilter{Until: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)}, 1},
		{"limit", ListFilter{Limit: 1}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := store.List(ctx, tc.filter)
			if err != nil {
				t.Fatalf("list: %v", err)
			}
			if len(rows) != tc.want {
				t.Fatalf("got %d rows, want %d", len(rows), tc.want)
			}
		})
	}
	rows, err := store.List(ctx, ListFilter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if rows[len(rows)-1].ServerID != "2" {
		t.Fatalf("oldest message must be last, got %v", []string{rows[len(rows)-1].ServerID})
	}
	if rows[0].Date.Before(rows[len(rows)-1].Date) {
		t.Fatalf("listing must be newest first: %v", rows[0].Date)
	}
}

func TestBodyMIMEAndDeleteRoundTrip(t *testing.T) {
	ctx := context.Background()
	store, writer := newCache(t)
	if _, err := writer.UpsertMessage(ctx, sampleMessage("1", "Inbox")); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := writer.SetMIME(ctx, "Inbox", "1", []byte("raw")); err != nil {
		t.Fatalf("mime: %v", err)
	}
	raw, err := store.MIME(ctx, "Inbox", "1")
	if err != nil || string(raw) != "raw" {
		t.Fatalf("mime = %q, %v", raw, err)
	}
	if missing, err := store.MIME(ctx, "Inbox", "absent"); err != nil || missing != nil {
		t.Fatalf("missing mime = %q, %v", missing, err)
	}
	if count, err := store.CountMessages(ctx, "Inbox"); err != nil || count != 1 {
		t.Fatalf("count = %d, %v", count, err)
	}
	if err := writer.DeleteMessage(ctx, "Inbox", "1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if count, err := store.CountMessages(ctx, "Inbox"); err != nil || count != 0 {
		t.Fatalf("count after delete = %d, %v", count, err)
	}
}
