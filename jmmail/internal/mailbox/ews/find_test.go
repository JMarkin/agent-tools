package ews

import (
	"context"
	"strings"
	"testing"
	"time"

	ewsclient "github.com/mhewedy/ews"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
)

const findItemFixture = `<?xml version="1.0" encoding="utf-8"?>
<Envelope xmlns="http://schemas.xmlsoap.org/soap/envelope/">
  <Body>
    <FindItemResponse xmlns:m="http://schemas.microsoft.com/exchange/services/2006/messages">
      <ResponseMessages>
        <FindItemResponseMessage ResponseClass="Success">
          <ResponseCode>NoError</ResponseCode>
          <RootFolder TotalItemsInView="1">
            <Items>
              <Message>
                <ItemId Id="item-1" ChangeKey="ck"/>
                <Subject>Re: доступ к стенду</Subject>
                <DateTimeReceived>2026-11-12T09:14:00Z</DateTimeReceived>
                <IsRead>false</IsRead>
                <Size>2048</Size>
                <HasAttachments>true</HasAttachments>
                <From><Mailbox><Name>Ivan Petrov</Name><EmailAddress>ip@example.com</EmailAddress></Mailbox></From>
                <ToRecipients><Mailbox><EmailAddress>me@example.com</EmailAddress></Mailbox></ToRecipients>
              </Message>
            </Items>
          </RootFolder>
        </FindItemResponseMessage>
      </ResponseMessages>
    </FindItemResponse>
  </Body>
</Envelope>`

func TestSyncMapsHeadersAndAdvancesMarker(t *testing.T) {
	fake := &fakeTransport{responses: []string{findItemFixture}}
	backend := newBackend(fake)
	marker := mailboxMarker(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))

	summaries, err := backend.Sync(context.Background(), "Inbox", marker)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(summaries) != 1 {
		t.Fatalf("summaries = %d", len(summaries))
	}
	got := summaries[0]
	if got.ServerID != "item-1" || got.Folder != "Inbox" {
		t.Fatalf("identity = %+v", got)
	}
	if got.Subject != "Re: доступ к стенду" {
		t.Fatalf("subject = %q", got.Subject)
	}
	if got.Sender != "Ivan Petrov <ip@example.com>" {
		t.Fatalf("sender = %q", got.Sender)
	}
	if len(got.Recipients) != 1 || got.Recipients[0] != "me@example.com" {
		t.Fatalf("recipients = %v", got.Recipients)
	}
	if got.IsRead || got.Size != 2048 || !got.HasAttachments {
		t.Fatalf("flags = %+v", got)
	}
	if !got.Date.Equal(time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC)) {
		t.Fatalf("date = %v", got.Date)
	}
	advanced, ok := backend.Marker("Inbox")
	if !ok || !advanced.LastSync.Equal(got.Date) {
		t.Fatalf("marker = %+v ok=%v", advanced, ok)
	}
	if len(fake.bodies) != 1 || !strings.Contains(fake.bodies[0], "2026-11-01T00:00:00Z") {
		t.Fatalf("the marker did not restrict the query: %v", fake.bodies)
	}
}

func TestSyncPagesUntilShortPage(t *testing.T) {
	first := longItemPage(2)
	fake := &fakeTransport{responses: []string{first, findItemFixture}}
	backend := newBackend(fake)
	summaries, err := backend.Sync(context.Background(), "Inbox", mailboxMarker(time.Time{}))
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(fake.bodies) > 1 {
		t.Fatalf("a short first page must end the loop, got %d requests", len(fake.bodies))
	}
	if len(summaries) != 2 {
		t.Fatalf("summaries = %d", len(summaries))
	}
}

// TestSyncFallsBackWhenFarmRejectsConversationID pins the x5 workaround: the
// first page fails on message:ConversationId, the retry goes out without it and
// the rest of the sync keeps the slim shape.
func TestSyncFallsBackWhenFarmRejectsConversationID(t *testing.T) {
	soapFault := &ewsclient.SoapError{Fault: &ewsclient.Fault{Faultstring: "The request is invalid."}}
	fake := &fakeTransport{callErrs: []error{soapFault}, responses: []string{findItemFixture}}
	backend := newBackend(fake)

	summaries, err := backend.Sync(context.Background(), "Inbox", mailboxMarker(time.Time{}))
	if err != nil {
		t.Fatalf("sync after fallback: %v", err)
	}
	if len(summaries) != 1 {
		t.Fatalf("summaries = %d", len(summaries))
	}
	if len(fake.bodies) != 2 {
		t.Fatalf("expected the failed page and the retry, got %d requests", len(fake.bodies))
	}
	if !strings.Contains(fake.bodies[0], `FieldURI="message:ConversationId"`) {
		t.Fatalf("the first page must still ask for the conversation id: %s", fake.bodies[0])
	}
	if strings.Contains(fake.bodies[1], "ConversationId") {
		t.Fatalf("the retry must drop the conversation id: %s", fake.bodies[1])
	}
	if backend.conversationID() {
		t.Fatal("the fallback must stick for the session")
	}
}

func TestSyncRejectsFaultResponse(t *testing.T) {
	fault := `<Envelope><Body><FindItemResponse><ResponseMessages><FindItemResponseMessage>
		<ResponseCode>ErrorItemNotFound</ResponseCode></FindItemResponseMessage></ResponseMessages>
		</FindItemResponse></Body></Envelope>`
	backend := newBackend(&fakeTransport{responses: []string{fault}})
	_, err := backend.Sync(context.Background(), "Inbox", mailboxMarker(time.Time{}))
	if errs.Code(err) != errs.CodeUnreachable {
		t.Fatalf("code = %d (%v)", errs.Code(err), err)
	}
}

func TestFetchMIMEDecodesContent(t *testing.T) {
	fixture := `<Envelope><Body><GetItemResponse><ResponseMessages><GetItemResponseMessage>
		<ResponseCode>NoError</ResponseCode><Items><Message>
		<MimeContent>bWVzc2FnZQ==</MimeContent>
		</Message></Items></GetItemResponseMessage></ResponseMessages>
		</GetItemResponse></Body></Envelope>`
	backend := newBackend(&fakeTransport{responses: []string{fixture}})
	raw, err := backend.FetchMIME(context.Background(), "Inbox", "item-1")
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if string(raw) != "message" {
		t.Fatalf("raw = %q", raw)
	}
}

func TestFetchMIMEReportsMissingMessage(t *testing.T) {
	empty := `<Envelope><Body><GetItemResponse><ResponseMessages><GetItemResponseMessage>
		<ResponseCode>NoError</ResponseCode><Items></Items></GetItemResponseMessage>
		</ResponseMessages></GetItemResponse></Body></Envelope>`
	backend := newBackend(&fakeTransport{responses: []string{empty}})
	_, err := backend.FetchMIME(context.Background(), "Inbox", "item-9")
	if errs.Code(err) != errs.CodeNotFound {
		t.Fatalf("code = %d (%v)", errs.Code(err), err)
	}
}

func TestFolderRefRejectsUnknownFolder(t *testing.T) {
	backend := newBackend(&fakeTransport{responses: []string{folderFixture}})
	_, err := backend.Sync(context.Background(), "Absent", mailboxMarker(time.Time{}))
	if errs.Code(err) != errs.CodeNotFound {
		t.Fatalf("code = %d (%v)", errs.Code(err), err)
	}
}

func TestDecodeMIMERejectsGarbage(t *testing.T) {
	if _, err := decodeMIME("not base64 !!"); err == nil {
		t.Fatal("expected a decode failure")
	}
}

// longItemPage renders one page of items so a full page keeps paging.
func longItemPage(count int) string {
	var b strings.Builder
	b.WriteString(`<Envelope><Body><FindItemResponse><ResponseMessages>
		<FindItemResponseMessage><ResponseCode>NoError</ResponseCode><RootFolder><Items>`)
	for i := 0; i < count; i++ {
		b.WriteString(`<Message><ItemId Id="item-`)
		b.WriteString(string(rune('a' + i)))
		b.WriteString(`"/><Subject>s</Subject><DateTimeReceived>2026-11-12T09:14:00Z</DateTimeReceived></Message>`)
	}
	b.WriteString(`</Items></RootFolder></FindItemResponseMessage>
		</ResponseMessages></FindItemResponse></Body></Envelope>`)
	return b.String()
}

// mailboxMarker keeps the test call sites short.
func mailboxMarker(stamp time.Time) mailbox.Marker { return mailbox.Marker{LastSync: stamp} }

func TestBackendThreadsTheCallerContext(t *testing.T) {
	cases := map[string]struct {
		responses []string
		call      func(*Backend, context.Context)
	}{
		"folders": {[]string{folderFixture}, func(b *Backend, ctx context.Context) {
			_, _ = b.Folders(ctx)
		}},
		"sync": {[]string{findItemFixture}, func(b *Backend, ctx context.Context) {
			_, _ = b.Sync(ctx, "Inbox", mailboxMarker(time.Time{}))
		}},
		"fetchmime": {[]string{findItemFixture}, func(b *Backend, ctx context.Context) {
			_, _ = b.FetchMIME(ctx, "Inbox", "item-1")
		}},
		"calendar": {[]string{calendarFixture}, func(b *Backend, ctx context.Context) {
			_, _ = b.Calendar(ctx, time.Now(), time.Now())
		}},
		"contacts": {[]string{contactsFixture, peopleFixture}, func(b *Backend, ctx context.Context) {
			_, _ = b.Contacts(ctx, "Ivan", 10)
		}},
		"tasks": {[]string{tasksFixture}, func(b *Backend, ctx context.Context) {
			_, _ = b.Tasks(ctx)
		}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fake := &fakeTransport{responses: tc.responses}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			tc.call(newBackend(fake), ctx)
			if fake.ctx != ctx {
				t.Fatalf("%s dropped the caller context", name)
			}
		})
	}
}
