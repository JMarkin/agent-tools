package cache

import (
	"bytes"
	"context"
	"os"
	"testing"
)

func TestAttachmentMetadataRoundTrip(t *testing.T) {
	ctx := context.Background()
	store, writer := newCache(t)
	want := Attachment{MessageID: "1", FileName: "report.pdf", ContentType: "application/pdf", Size: 12, Kind: "pdf"}
	if err := writer.PutAttachment(ctx, want); err != nil {
		t.Fatalf("put: %v", err)
	}
	found, err := store.Attachment(ctx, "1", "report.pdf")
	if err != nil || found == nil {
		t.Fatalf("get: %v", err)
	}
	if found.ContentType != want.ContentType || found.Size != want.Size || found.Kind != want.Kind {
		t.Fatalf("found = %+v", found)
	}
	list, err := store.Attachments(ctx, "1")
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if missing, err := store.Attachment(ctx, "1", "absent.txt"); err != nil || missing != nil {
		t.Fatalf("absent = %+v, %v", missing, err)
	}
}

func TestSavePayloadReusesTheDigest(t *testing.T) {
	store, writer := newCache(t)
	data := []byte("payload")
	firstDigest, firstPath, err := writer.SavePayload(data)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	secondDigest, secondPath, err := writer.SavePayload(data)
	if err != nil {
		t.Fatalf("save again: %v", err)
	}
	if firstDigest != secondDigest || firstPath != secondPath {
		t.Fatalf("payload not content addressed: %q/%q vs %q/%q",
			firstDigest, firstPath, secondDigest, secondPath)
	}
	if _, err := os.Stat(firstPath); err != nil {
		t.Fatalf("payload missing: %v", err)
	}
	read, err := store.Payload(firstDigest)
	if err != nil || !bytes.Equal(read, data) {
		t.Fatalf("payload = %q, %v", read, err)
	}
	if _, err := store.Payload("ab"); err == nil {
		t.Fatal("a short digest is not a path")
	}
}

func TestPayloadPathRejectsEmptyDigest(t *testing.T) {
	store, _ := newCache(t)
	if got := store.PayloadPath(""); got != "" {
		t.Fatalf("path = %q, want empty", got)
	}
}
