package ews

import (
	"encoding/xml"
	"fmt"
	"strings"
	"time"
)

// pageSize keeps one FindItem round trip bounded; the loop pages until a short page.
const pageSize = 100

// wellKnownFolder are the EWS distinguished ids for the top-level folders; the
// config still names its folders, these only translate a name the server knows.
var wellKnownFolder = map[string]string{
	"Inbox":         "inbox",
	"Sent":          "sentitems",
	"Drafts":        "drafts",
	"Deleted Items": "deleteditems",
	"Calendar":      "calendar",
	"Contacts":      "contacts",
	"Tasks":         "tasks",
}

// findFolderEnvelope lists children of one folder, paged.
func findFolderEnvelope(base string, offset, limit int) string {
	source := distinguished(base)
	return fmt.Sprintf(`<m:FindFolder Traversal="Deep">`+
		`<m:FolderShape><t:BaseShape>Default</t:BaseShape><t:AdditionalProperties>`+
		`<t:FieldURI FieldURI="folder:DisplayName"/>`+
		`<t:FieldURI FieldURI="folder:TotalCount"/>`+
		`<t:FieldURI FieldURI="folder:UnreadCount"/>`+
		`</t:AdditionalProperties></m:FolderShape>`+
		`%s<m:ParentFolderIds>%s</m:ParentFolderIds></m:FindFolder>`,
		folderPageView(offset, limit), source)
}

// findItemEnvelope asks for headers, optionally restricted by a receive date.
func findItemEnvelope(target folderRef, restriction string, offset, limit int, withConversationID bool) string {
	return fmt.Sprintf(`<m:FindItem Traversal="Shallow">`+
		`%s%s%s%s%s</m:FindItem>`,
		itemShape(withConversationID), pageView(offset, limit),
		sortByReceived, restriction, folderIDs(target))
}

// findCalendarEnvelope reads a date range without touching the mail folders.
func findCalendarEnvelope(start, end time.Time, limit int) string {
	return fmt.Sprintf(`<m:FindItem Traversal="Shallow">`+
		`<m:ItemShape><t:BaseShape>IdOnly</t:BaseShape><t:AdditionalProperties>`+
		`<t:FieldURI FieldURI="item:Subject"/>`+
		`<t:FieldURI FieldURI="calendar:Start"/>`+
		`<t:FieldURI FieldURI="calendar:End"/>`+
		`<t:FieldURI FieldURI="calendar:Location"/>`+
		`</t:AdditionalProperties></m:ItemShape>`+
		`<m:CalendarView MaxEntriesReturned="%d" StartDate="%s" EndDate="%s"/>`+
		`%s</m:FindItem>`, limit, start.UTC().Format(time.RFC3339), end.UTC().Format(time.RFC3339),
		folderIDs(folderRef{Name: "Calendar", Distinguished: true, ID: "calendar"}))
}

// findTasksEnvelope lists tasks that are not completed yet. Some Exchange
// farms compare task:Status only against the numeric enum value; Completed = 2.
func findTasksEnvelope(limit int) string {
	restriction := `<m:Restriction><t:IsNotEqualTo><t:FieldURI FieldURI="task:Status"/>` +
		`<t:FieldURIOrConstant><t:Constant Value="2"/></t:FieldURIOrConstant>` +
		`</t:IsNotEqualTo></m:Restriction>`
	return fmt.Sprintf(`<m:FindItem Traversal="Shallow">`+
		`<m:ItemShape><t:BaseShape>IdOnly</t:BaseShape><t:AdditionalProperties>`+
		`<t:FieldURI FieldURI="item:Subject"/>`+
		`<t:FieldURI FieldURI="task:DueDate"/>`+
		`<t:FieldURI FieldURI="task:Status"/>`+
		`</t:AdditionalProperties></m:ItemShape>`+
		`%s%s%s</m:FindItem>`, pageView(0, limit), restriction,
		folderIDs(folderRef{Name: "Tasks", Distinguished: true, ID: "tasks"}))
}

// findContactsEnvelope reads the personal contacts folder by display name.
// Some Exchange farms reject every explicit contact:* FieldURI; BaseShape Default
// carries DisplayName and EmailAddresses. The name filter runs client-side.
func findContactsEnvelope(limit int) string {
	return fmt.Sprintf(`<m:FindItem Traversal="Shallow">`+
		`<m:ItemShape><t:BaseShape>Default</t:BaseShape></m:ItemShape>`+
		`%s%s</m:FindItem>`, pageView(0, limit),
		folderIDs(folderRef{Name: "Contacts", Distinguished: true, ID: "contacts"}))
}

// findPeopleEnvelope searches the directory for a name.
func findPeopleEnvelope(query string, limit int) string {
	return fmt.Sprintf(`<m:FindPeople>`+
		`<m:PersonaShape><t:BaseShape>IdOnly</t:BaseShape><t:AdditionalProperties>`+
		`<t:FieldURI FieldURI="persona:DisplayName"/>`+
		`<t:FieldURI FieldURI="persona:EmailAddress"/>`+
		`<t:FieldURI FieldURI="persona:EmailAddresses"/>`+
		`</t:AdditionalProperties></m:PersonaShape>`+
		`%s<m:QueryString>%s</m:QueryString>%s</m:FindPeople>`,
		pageView(0, limit), xmlEscape(query),
		folderIDs(folderRef{Name: "Directory", Distinguished: true, ID: "directory"}))
}

// getMIMEnvelope pulls the whole RFC822 message in one read-only call.
func getMIMEnvelope(serverID string) string {
	return fmt.Sprintf(`<m:GetItem>`+
		`<m:ItemShape><t:BaseShape>IdOnly</t:BaseShape><t:IncludeMimeContent>true</t:IncludeMimeContent></m:ItemShape>`+
		`<m:ItemIds><t:ItemId Id='%s'/></m:ItemIds></m:GetItem>`, xmlEscape(serverID))
}

// Some Exchange farms reject item:IsRead as an explicit FieldURI; BaseShape Default
// carries it (with Subject/From/Size/HasAttachments). It never returns
// ToRecipients at all, so Recipients stays empty. DateTimeReceived is missing
// from Default and must be added explicitly, and so is the threaded identity:
// message:ConversationId is the only grouping key Exchange offers. Farms that
// reject it get the one-shot retry in findItemPage.
func itemShape(withConversationID bool) string {
	shape := `<m:ItemShape><t:BaseShape>Default</t:BaseShape><t:AdditionalProperties>` +
		`<t:FieldURI FieldURI="item:DateTimeReceived"/>`
	if withConversationID {
		shape += `<t:FieldURI FieldURI="message:ConversationId"/>`
	}
	return shape + `</t:AdditionalProperties></m:ItemShape>`
}

const sortByReceived = `<m:SortOrder><t:FieldOrder Order="Descending">` +
	`<t:FieldURI FieldURI="item:DateTimeReceived"/></t:FieldOrder></m:SortOrder>`

// Some Exchange farms reject contact:DisplayName in SortOrder; sort on the client.
func pageView(offset, limit int) string {
	return fmt.Sprintf(`<m:IndexedPageItemView MaxEntriesReturned="%d" Offset="%d" BasePoint="Beginning"/>`,
		limit, offset)
}

// FindFolder needs IndexedPageFolderView; IndexedPageItemView there makes the
// server answer ErrorInvalidIdMalformed.
func folderPageView(offset, limit int) string {
	return fmt.Sprintf(`<m:IndexedPageFolderView MaxEntriesReturned="%d" Offset="%d" BasePoint="Beginning"/>`,
		limit, offset)
}

func folderIDs(target folderRef) string {
	return `<m:ParentFolderIds>` + folderIDElement(target) + `</m:ParentFolderIds>`
}

func folderIDElement(target folderRef) string {
	if target.Distinguished || target.ID == "" {
		return distinguished(target.ID)
	}
	return fmt.Sprintf(`<t:FolderId Id='%s'/>`, xmlEscape(target.ID))
}

func distinguished(id string) string {
	if id == "" {
		return `<t:DistinguishedFolderId Id="msgfolderroot"/>`
	}
	return fmt.Sprintf(`<t:DistinguishedFolderId Id='%s'/>`, xmlEscape(id))
}

// receivedAfter restricts a FindItem to mail newer than the marker.
func receivedAfter(stamp time.Time) string {
	if stamp.IsZero() {
		return ""
	}
	return `<m:Restriction><t:IsGreaterThanOrEqualTo><t:FieldURI FieldURI="item:DateTimeReceived"/>` +
		`<t:FieldURIOrConstant><t:Constant Value="` + stamp.UTC().Format(time.RFC3339) + `"/>` +
		`</t:FieldURIOrConstant></t:IsGreaterThanOrEqualTo></m:Restriction>`
}

func xmlEscape(value string) string {
	var b strings.Builder
	if err := xml.EscapeText(&b, []byte(value)); err != nil {
		return value
	}
	return b.String()
}

// responseCode is the per-message status every EWS answer carries.
func responseCode(code string) error {
	if code == "" || code == "NoError" {
		return nil
	}
	return fmt.Errorf("ews response %s", code)
}
