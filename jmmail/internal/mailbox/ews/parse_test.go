package ews

import (
	"context"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
)

const folderFixture = `<Envelope><Body><FindFolderResponse><ResponseMessages>
	<FindFolderResponseMessage><ResponseCode>NoError</ResponseCode>
	<RootFolder TotalItemsInView="3"><Folders>
		<Folder><FolderId Id="f-inbox"/><ParentFolderId Id="root"/><DisplayName>Inbox</DisplayName>
			<TotalCount>240</TotalCount><UnreadCount>12</UnreadCount></Folder>
		<Folder><FolderId Id="f-reports"/><ParentFolderId Id="f-inbox"/><DisplayName>Reports</DisplayName></Folder>
		<Folder><FolderId Id="f-sent"/><ParentFolderId Id="root"/><DisplayName>Sent</DisplayName></Folder>
	</Folders></RootFolder></FindFolderResponseMessage>
	</ResponseMessages></FindFolderResponse></Body></Envelope>`

func TestFoldersNormalisePaths(t *testing.T) {
	backend := &Backend{
		transport: &fakeTransport{responses: []string{folderFixture}},
		folders:   make(map[string]folderRef),
		markers:   make(map[string]mailbox.Marker),
	}
	folders, err := backend.Folders(t.Context())
	if err != nil {
		t.Fatalf("folders: %v", err)
	}
	names := make([]string, 0, len(folders))
	for _, folder := range folders {
		names = append(names, folder.Name)
	}
	joined := strings.Join(names, ",")
	if !strings.Contains(joined, "Inbox") || !strings.Contains(joined, "Inbox/Reports") {
		t.Fatalf("names = %v", names)
	}
	sorted := append([]string{}, names...)
	sortStrings(sorted)
	for i := range names {
		if names[i] != sorted[i] {
			t.Fatalf("folders must come sorted: %v", names)
		}
	}
	ref, ok := backend.folders["Inbox/Reports"]
	if !ok || ref.ID != "f-reports" {
		t.Fatalf("nested folder ref = %+v ok=%v", ref, ok)
	}
}

func TestFolderPathUsesParentDisplayName(t *testing.T) {
	names := map[string]string{"f-inbox": "Inbox"}
	folder := rawFolder{DisplayName: "Reports"}
	folder.ParentID.ID = "f-inbox"
	if got := folderPath(folder, names); got != "Inbox/Reports" {
		t.Fatalf("path = %q", got)
	}
	orphan := rawFolder{DisplayName: "Sent"}
	orphan.ParentID.ID = "unknown"
	if got := folderPath(orphan, names); got != "Sent" {
		t.Fatalf("orphan path = %q", got)
	}
}

func TestParseFolderPages(t *testing.T) {
	page, err := parseFolderPages(folderEnvelope{})
	if err == nil {
		t.Fatal("an empty answer must fail")
	}
	if page.done {
		t.Fatal("empty answer is not a page")
	}
}

// conversationFixture carries the conversation identity on one item and nothing
// on the other: an absent field must stay empty, not fail the sync.
const conversationFixture = `<Envelope><Body><FindItemResponse><ResponseMessages>
	<FindItemResponseMessage><ResponseCode>NoError</ResponseCode>
	<RootFolder TotalItemsInView="2"><Items>
		<Message><ItemId Id="item-1"/><Subject>Re: стенд</Subject>
			<InternetMessageId>&lt;b@example.com&gt;</InternetMessageId>
			<ConversationId>AAQkAGU2YmM0</ConversationId></Message>
		<Message><ItemId Id="item-2"/><Subject>без идентификаторов</Subject></Message>
	</Items></RootFolder></FindItemResponseMessage>
	</ResponseMessages></FindItemResponse></Body></Envelope>`

func TestSyncCapturesConversationIdentity(t *testing.T) {
	backend := newBackend(&fakeTransport{responses: []string{conversationFixture}})

	rows, err := backend.Sync(context.Background(), "Inbox", mailboxMarker(time.Time{}))
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	if rows[0].ConversationID != "AAQkAGU2YmM0" {
		t.Fatalf("conversation id = %q", rows[0].ConversationID)
	}
	if rows[0].MessageID != "<b@example.com>" {
		t.Fatalf("message id = %q", rows[0].MessageID)
	}
	if rows[1].ConversationID != "" || rows[1].MessageID != "" || rows[1].InReplyTo != "" {
		t.Fatalf("an item without ids = %+v", rows[1])
	}
}

// TestItemShapeRequestsTheConversationID pins the Default shape the sync asks for.
func TestItemShapeRequestsTheConversationID(t *testing.T) {
	query := findItemEnvelope(folderRef{ID: "folder-inbox"}, "", 0, pageSize, true)
	if !strings.Contains(query, `FieldURI="message:ConversationId"`) {
		t.Fatalf("the item shape lost the conversation id: %s", query)
	}
	if !strings.Contains(query, "<t:BaseShape>Default</t:BaseShape>") {
		t.Fatalf("the item shape must stay on Default: %s", query)
	}
	plain := findItemEnvelope(folderRef{ID: "folder-inbox"}, "", 0, pageSize, false)
	if strings.Contains(plain, "ConversationId") {
		t.Fatalf("the fallback shape still asks for the conversation id: %s", plain)
	}
}
