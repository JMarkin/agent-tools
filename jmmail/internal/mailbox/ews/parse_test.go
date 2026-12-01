package ews

import (
	"strings"
	"testing"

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
