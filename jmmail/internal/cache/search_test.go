package cache

import (
	"context"
	"testing"
)

func withSubject(msg Message, subject string) Message {
	msg.Subject = subject
	return msg
}

func seedSearch(t *testing.T) *Cache {
	t.Helper()
	ctx := context.Background()
	store, writer := newCache(t)
	rows := []struct {
		msg  Message
		body string
	}{
		{withSubject(sampleMessage("1", "Inbox"), "планёрка"), "стенд для проверки релиза"},
		{withSubject(sampleMessage("2", "Inbox"), "оплата"), "счёт на оплату"},
		{withSubject(sampleMessage("3", "Sent"), "согласование"), "стенд согласован"},
	}
	for _, row := range rows {
		if _, err := writer.UpsertMessage(ctx, row.msg); err != nil {
			t.Fatalf("insert: %v", err)
		}
		if err := writer.SetBody(ctx, row.msg.Folder, row.msg.ServerID, row.body, false); err != nil {
			t.Fatalf("body: %v", err)
		}
	}
	return store
}

func TestSearchFindsBodiesAcrossFolders(t *testing.T) {
	ctx := context.Background()
	store := seedSearch(t)
	rows, err := store.Search(ctx, SearchFilter{Query: "стенд"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("matches = %d, want 2", len(rows))
	}
	limited, err := store.Search(ctx, SearchFilter{Query: "стенд", Limit: 1})
	if err != nil || len(limited) != 1 {
		t.Fatalf("limit: %d matches, %v", len(limited), err)
	}
	folderOnly, err := store.Search(ctx, SearchFilter{Query: "стенд", Folder: "Sent"})
	if err != nil || len(folderOnly) != 1 || folderOnly[0].ServerID != "3" {
		t.Fatalf("folder filter: %+v, %v", folderOnly, err)
	}
}

func TestSearchFieldFilter(t *testing.T) {
	ctx := context.Background()
	store := seedSearch(t)
	bodyOnly, err := store.Search(ctx, SearchFilter{Query: "счёт", Field: "body"})
	if err != nil || len(bodyOnly) != 1 {
		t.Fatalf("body field: %d, %v", len(bodyOnly), err)
	}
	subjectOnly, err := store.Search(ctx, SearchFilter{Query: "счёт", Field: "subject"})
	if err != nil || len(subjectOnly) != 0 {
		t.Fatalf("subject field must not match a body: %d, %v", len(subjectOnly), err)
	}
	senderOnly, err := store.Search(ctx, SearchFilter{Query: "Ivan", Field: "sender"})
	if err != nil || len(senderOnly) != 3 {
		t.Fatalf("sender field: %d, %v", len(senderOnly), err)
	}
}

func TestSearchRejectsEmptyAndSurvivesPunctuation(t *testing.T) {
	ctx := context.Background()
	store := seedSearch(t)
	if _, err := store.Search(ctx, SearchFilter{Query: "   "}); err == nil {
		t.Fatal("an empty query must fail, not list everything")
	}
	if _, err := store.Search(ctx, SearchFilter{Query: "стенд", Field: "nonsense"}); err == nil {
		t.Fatal("an unknown field must fail")
	}
	// FTS5 operators and quotes must not reach the parser raw.
	if _, err := store.Search(ctx, SearchFilter{Query: `"стенд" AND (NOT`}); err != nil {
		t.Fatalf("punctuation broke the query: %v", err)
	}
}

func TestSearchFindsHeadersWhenBodyIsNotCached(t *testing.T) {
	ctx := context.Background()
	store, writer := newCache(t)
	msg := sampleMessage("9", "Inbox")
	msg.Subject = "стенд без тела"
	if _, err := writer.UpsertMessage(ctx, msg); err != nil {
		t.Fatalf("insert: %v", err)
	}
	rows, err := store.Search(ctx, SearchFilter{Query: "стенд"})
	if err != nil || len(rows) != 1 {
		t.Fatalf("header-only match: %d, %v", len(rows), err)
	}
}
