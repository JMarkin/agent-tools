package ews

import (
	"context"
	"encoding/xml"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	ewsclient "github.com/mhewedy/ews"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
)

// fakeTransport records the SOAP bodies and answers with canned XML.
type fakeTransport struct {
	bodies    []string
	responses []string
	err       error
	// callErrs, when set, answers the first calls with errors, then responses resume.
	callErrs []error
	errIdx   int
	respIdx  int
	probeErr error
	ctx      context.Context
}

func (f *fakeTransport) call(ctx context.Context, body string) ([]byte, error) {
	f.ctx = ctx
	f.bodies = append(f.bodies, body)
	if f.callErrs != nil && f.errIdx < len(f.callErrs) {
		err := f.callErrs[f.errIdx]
		f.errIdx++
		return nil, err
	}
	if f.err != nil {
		return nil, f.err
	}
	if f.respIdx >= len(f.responses) {
		return nil, errors.New("fake: no response left")
	}
	response := f.responses[f.respIdx]
	f.respIdx++
	return []byte(response), nil
}

func (f *fakeTransport) callXML(ctx context.Context, body string, out any) error {
	response, err := f.call(ctx, body)
	if err != nil {
		return err
	}
	if err := xml.Unmarshal(response, out); err != nil {
		return errs.Unreachable("unreadable ews response: %v", err)
	}
	return nil
}

func (f *fakeTransport) probe(ctx context.Context) error {
	f.ctx = ctx
	return f.probeErr
}

func newBackend(fake *fakeTransport) *Backend {
	return &Backend{
		transport: fake,
		folders:   map[string]folderRef{"Inbox": {ID: "folder-inbox", Name: "Inbox"}},
		markers:   make(map[string]mailbox.Marker),
	}
}

func TestClassifyMapsFailuresToExitCodes(t *testing.T) {
	cases := []struct {
		name string
		err  error
		code int
	}{
		{"unauthorized", &ewsclient.HTTPError{StatusCode: 401, Status: "401"}, errs.CodeAuth},
		{"forbidden", &ewsclient.HTTPError{StatusCode: 403, Status: "403"}, errs.CodeAuth},
		{"wrong path", &ewsclient.HTTPError{StatusCode: 404, Status: "404"}, errs.CodeConfig},
		{"server error", &ewsclient.HTTPError{StatusCode: 500, Status: "500"}, errs.CodeUnreachable},
		{"soap credential fault", &ewsclient.SoapError{Fault: &ewsclient.Fault{
			Faultstring: "Invalid credentials"}}, errs.CodeAuth},
		{"soap other fault", &ewsclient.SoapError{Fault: &ewsclient.Fault{
			Faultstring: "Item not found"}}, errs.CodeNotFound},
		{"dial failure", &net.OpError{Op: "dial", Err: errors.New("no route")}, errs.CodeUnreachable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := errs.Code(classify(tc.err)); got != tc.code {
				t.Fatalf("code = %d, want %d", got, tc.code)
			}
		})
	}
}

func TestClassifyTagsUnknownAuthAsConfig(t *testing.T) {
	err := classify(unknownAuthError{value: "digest"})
	if errs.Code(err) != errs.CodeConfig {
		t.Fatalf("code = %d", errs.Code(err))
	}
	if !strings.Contains(err.Error(), "unknown ews auth type") {
		t.Fatalf("message = %q", err.Error())
	}
}

func TestReceivedAfterSkipsZeroMarker(t *testing.T) {
	if got := receivedAfter(time.Time{}); got != "" {
		t.Fatalf("zero marker must not restrict: %q", got)
	}
	stamp := time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)
	got := receivedAfter(stamp)
	if !strings.Contains(got, "2026-11-13T09:00:00Z") {
		t.Fatalf("restriction = %q", got)
	}
}

func TestFindItemEnvelopeCarriesShapeAndPaging(t *testing.T) {
	target := folderRef{ID: "abc", Name: "Inbox"}
	got := findItemEnvelope(target, receivedAfter(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)), 100, 50, true)
	for _, want := range []string{
		`t:BaseShape>Default`, `item:DateTimeReceived`,
		`MaxEntriesReturned="50"`, `Offset="100"`,
		`Order="Descending"`, `t:FolderId Id='abc'`, `2026-11-01T00:00:00Z`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("envelope misses %s:\n%s", want, got)
		}
	}
	if strings.Contains(got, `FieldURI="item:IsRead"`) {
		t.Errorf("some Exchange farms reject item:IsRead as FieldURI; BaseShape Default must carry it:\n%s", got)
	}
	if strings.Contains(got, `message:ToRecipients`) {
		t.Errorf("some Exchange farms never return ToRecipients; do not request it:\n%s", got)
	}
}

func TestFindFolderEnvelopeUsesFolderPageView(t *testing.T) {
	got := findFolderEnvelope("msgfolderroot", 100, 50)
	for _, want := range []string{
		`m:FindFolder Traversal="Deep"`, `DistinguishedFolderId Id='msgfolderroot'`,
		`m:IndexedPageFolderView MaxEntriesReturned="50" Offset="100"`,
		`<m:ParentFolderIds><t:DistinguishedFolderId Id='msgfolderroot'/></m:ParentFolderIds>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("envelope misses %s:\n%s", want, got)
		}
	}
	if strings.Contains(got, "IndexedPageItemView") {
		t.Errorf("FindFolder must not use IndexedPageItemView:\n%s", got)
	}
}

func TestCalendarAndTaskEnvelopes(t *testing.T) {
	start := time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 7)
	calendar := findCalendarEnvelope(start, end, 20)
	for _, want := range []string{
		`CalendarView MaxEntriesReturned="20"`,
		`StartDate="2026-11-14T00:00:00Z"`, `EndDate="2026-11-21T00:00:00Z"`,
		`Id='calendar'`, `FieldURI="item:Subject"`,
	} {
		if !strings.Contains(calendar, want) {
			t.Errorf("calendar envelope misses %s", want)
		}
	}
	if strings.Contains(calendar, `FieldURI="calendar:Subject"`) {
		t.Errorf("some Exchange farms reject calendar:Subject; use item:Subject:\n%s", calendar)
	}
	tasks := findTasksEnvelope(10)
	for _, want := range []string{`Id='tasks'`, `task:Status`, `Value="2"`} {
		if !strings.Contains(tasks, want) {
			t.Errorf("tasks envelope misses %s", want)
		}
	}
	people := findPeopleEnvelope(`Ann "A"`, 5)
	if !strings.Contains(people, `Ann &#34;A&#34;`) {
		t.Errorf("query is not escaped: %s", people)
	}
}

func TestGetMIMEnvelopeRequestsMimeContent(t *testing.T) {
	got := getMIMEnvelope("item-1")
	for _, want := range []string{"IncludeMimeContent>true", `ItemId Id='item-1'`} {
		if !strings.Contains(got, want) {
			t.Errorf("envelope misses %s", want)
		}
	}
}

func TestResponseCode(t *testing.T) {
	if err := responseCode("NoError"); err != nil {
		t.Fatalf("NoError must pass: %v", err)
	}
	if err := responseCode(""); err != nil {
		t.Fatalf("empty code must pass: %v", err)
	}
	if err := responseCode("ErrorItemNotFound"); err == nil {
		t.Fatal("a fault code must fail")
	}
}

func TestParseStampLayouts(t *testing.T) {
	for _, raw := range []string{"2026-11-13T09:00:00Z", "2026-11-13T09:00:00"} {
		if got := parseStamp(raw); got.IsZero() {
			t.Fatalf("%q did not parse", raw)
		}
	}
	if got := parseStamp("nonsense"); !got.IsZero() {
		t.Fatalf("nonsense parsed to %v", got)
	}
}

// clientFunc adapts a function to the ewsClient seam so a test can stall one send.
type clientFunc func([]byte) ([]byte, error)

func (f clientFunc) SendAndReceive(body []byte) ([]byte, error) { return f(body) }

func TestCallGivesUpOnAStalledSend(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	tr := &transport{
		client:  clientFunc(func([]byte) ([]byte, error) { <-release; return nil, nil }),
		timeout: 20 * time.Millisecond,
	}

	start := time.Now()
	_, err := tr.call(context.Background(), "<body/>")
	elapsed := time.Since(start)

	if errs.Code(err) != errs.CodeUnreachable {
		t.Fatalf("code = %d, want %d (%v)", errs.Code(err), errs.CodeUnreachable, err)
	}
	if elapsed > time.Second {
		t.Fatalf("call returned after %s, want the deadline to fire", elapsed)
	}
}

func TestCallSkipsTheSendWhenTheContextIsSpent(t *testing.T) {
	sends := 0
	tr := &transport{client: clientFunc(func([]byte) ([]byte, error) {
		sends++
		return nil, nil
	})}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := tr.call(ctx, "<body/>")

	if errs.Code(err) != errs.CodeUnreachable {
		t.Fatalf("code = %d, want %d (%v)", errs.Code(err), errs.CodeUnreachable, err)
	}
	if sends != 0 {
		t.Fatalf("the send ran %d times, want a short circuit", sends)
	}
}
