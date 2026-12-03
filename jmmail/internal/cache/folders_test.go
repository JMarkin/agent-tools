package cache

import (
	"context"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
)

func TestFolderMarkerRoundTrip(t *testing.T) {
	ctx := context.Background()
	store, writer := newCache(t)
	state := FolderState{
		Name:         "Inbox/Reports",
		Marker:       mailbox.Marker{LastSync: time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)},
		FullSyncDone: true,
	}
	if err := writer.SaveFolder(ctx, state); err != nil {
		t.Fatalf("save: %v", err)
	}
	stored, ok, err := store.Folder(ctx, state.Name)
	if err != nil || !ok {
		t.Fatalf("read: %v ok=%v", err, ok)
	}
	if !stored.Marker.LastSync.Equal(state.Marker.LastSync) || !stored.FullSyncDone {
		t.Fatalf("stored = %+v", stored)
	}
}

func TestFolderKeepsIMAPMarkerFields(t *testing.T) {
	ctx := context.Background()
	store, writer := newCache(t)
	state := FolderState{
		Name:   "Inbox",
		Marker: mailbox.Marker{UIDValidity: 123, UIDNext: 456, ModSeq: 789},
	}
	if err := writer.SaveFolder(ctx, state); err != nil {
		t.Fatalf("save: %v", err)
	}
	stored, _, err := store.Folder(ctx, "Inbox")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if stored.Marker.UIDValidity != 123 || stored.Marker.UIDNext != 456 || stored.Marker.ModSeq != 789 {
		t.Fatalf("marker = %+v", stored.Marker)
	}
}

func TestFolderMissingAndUnparsableMarker(t *testing.T) {
	ctx := context.Background()
	store, writer := newCache(t)
	if _, ok, err := store.Folder(ctx, "absent"); err != nil || ok {
		t.Fatalf("absent folder: ok=%v err=%v", ok, err)
	}
	if _, err := writer.DB.ExecContext(ctx,
		`INSERT INTO folders (folder, marker_json) VALUES ('Inbox', '{not json')`); err != nil {
		t.Fatalf("plant marker: %v", err)
	}
	stored, ok, err := store.Folder(ctx, "Inbox")
	if err != nil || !ok {
		t.Fatalf("read: %v ok=%v", err, ok)
	}
	if !stored.Marker.LastSync.IsZero() {
		t.Fatalf("a broken marker must read as absent, got %+v", stored.Marker)
	}
}

func TestFolderCountersComeFromMessages(t *testing.T) {
	ctx := context.Background()
	store, writer := newCache(t)
	if err := writer.SaveFolder(ctx, FolderState{Name: "Inbox"}); err != nil {
		t.Fatalf("save: %v", err)
	}
	unread := sampleMessage("1", "Inbox")
	read := sampleMessage("2", "Inbox")
	read.IsRead = true
	for _, msg := range []Message{unread, read} {
		if _, err := writer.UpsertMessage(ctx, msg); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	states, err := store.Folders(ctx)
	if err != nil {
		t.Fatalf("folders: %v", err)
	}
	if len(states) != 1 || states[0].Unread != 1 || states[0].Total != 2 {
		t.Fatalf("states = %+v", states)
	}
	if names := SortedNames(states); len(names) != 1 || names[0] != "Inbox" {
		t.Fatalf("names = %v", names)
	}
}

func TestDropFolderRemovesMail(t *testing.T) {
	ctx := context.Background()
	store, writer := newCache(t)
	if err := writer.SaveFolder(ctx, FolderState{Name: "Inbox"}); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := writer.UpsertMessage(ctx, sampleMessage("1", "Inbox")); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := writer.DropFolder(ctx, "Inbox"); err != nil {
		t.Fatalf("drop: %v", err)
	}
	if count, err := store.CountMessages(ctx, "Inbox"); err != nil || count != 0 {
		t.Fatalf("count = %d, %v", count, err)
	}
	if _, ok, err := store.Folder(ctx, "Inbox"); err != nil || ok {
		t.Fatalf("folder survived: ok=%v err=%v", ok, err)
	}
}

func TestClearFolderDropsMailAndKeepsThePosition(t *testing.T) {
	ctx := context.Background()
	store, writer := newCache(t)
	if err := writer.SaveFolder(ctx, FolderState{Name: "Inbox"}); err != nil {
		t.Fatalf("save: %v", err)
	}
	for _, msg := range []Message{sampleMessage("1", "Inbox"), sampleMessage("7", "Archive")} {
		if _, err := writer.UpsertMessage(ctx, msg); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	for _, a := range []Attachment{
		{MessageID: "1", FileName: "report.pdf", ContentType: "application/pdf"},
		{MessageID: "7", FileName: "notes.txt", ContentType: "text/plain"},
	} {
		if err := writer.PutAttachment(ctx, a); err != nil {
			t.Fatalf("attachment: %v", err)
		}
	}
	if err := writer.ClearFolder(ctx, "Inbox"); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if count, err := store.CountMessages(ctx, "Inbox"); err != nil || count != 0 {
		t.Fatalf("count = %d, %v", count, err)
	}
	if left, err := store.Attachments(ctx, "1"); err != nil || len(left) != 0 {
		t.Fatalf("attachments of the cleared folder = %+v (%v)", left, err)
	}
	if kept, err := store.Attachments(ctx, "7"); err != nil || len(kept) != 1 {
		t.Fatalf("attachments of another folder = %+v (%v)", kept, err)
	}
	if _, ok, err := store.Folder(ctx, "Inbox"); err != nil || !ok {
		t.Fatalf("the sync position must survive: ok=%v err=%v", ok, err)
	}
}

func TestLastSyncReadsNewestStamp(t *testing.T) {
	ctx := context.Background()
	store, writer := newCache(t)
	if stamp, err := store.LastSync(ctx); err != nil || !stamp.IsZero() {
		t.Fatalf("empty cache = %v, %v", stamp, err)
	}
	older := sampleMessage("1", "Inbox")
	older.SyncedAt = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	newer := sampleMessage("2", "Inbox")
	newer.SyncedAt = time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)
	for _, msg := range []Message{older, newer} {
		if _, err := writer.UpsertMessage(ctx, msg); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	stamp, err := store.LastSync(ctx)
	if err != nil {
		t.Fatalf("last sync: %v", err)
	}
	if !stamp.Equal(newer.SyncedAt) {
		t.Fatalf("last sync = %v, want %v", stamp, newer.SyncedAt)
	}
}
