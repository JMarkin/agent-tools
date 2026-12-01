package imap

import (
	"errors"
	"strings"
	"testing"
	"time"

	imapv2 "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
)

func TestNormalizeName(t *testing.T) {
	cases := []struct {
		name  string
		delim rune
		want  string
	}{
		{"INBOX", '/', "Inbox"},
		{"INBOX/Reports", '/', "Inbox/Reports"},
		{"Inbox.Reports", '.', "Inbox/Reports"},
		{"Other", '.', "Other"},
		{"Sent", '/', "Sent"},
	}
	for _, tc := range cases {
		if got := normalizeName(tc.name, tc.delim); got != tc.want {
			t.Errorf("%q (%q) = %q, want %q", tc.name, tc.delim, got, tc.want)
		}
	}
}

func TestServerNameCanonicalisesInbox(t *testing.T) {
	cases := map[string]string{
		"Inbox":         "INBOX",
		"inbox":         "INBOX",
		"Inbox/Reports": "INBOX/Reports",
		"Sent":          "Sent",
	}
	for in, want := range cases {
		if got := serverName(in); got != want {
			t.Errorf("serverName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNotSelectable(t *testing.T) {
	selectable := &imapv2.ListData{Mailbox: "Inbox"}
	if notSelectable(selectable) {
		t.Error("a plain mailbox is selectable")
	}
	for _, attr := range []imapv2.MailboxAttr{imapv2.MailboxAttrNoSelect, imapv2.MailboxAttrNonExistent} {
		data := &imapv2.ListData{Mailbox: "X", Attrs: []imapv2.MailboxAttr{attr}}
		if !notSelectable(data) {
			t.Errorf("%v must be skipped", attr)
		}
	}
}

func TestFolderOfReadsCounters(t *testing.T) {
	total, unseen := uint32(240), uint32(12)
	folder := folderOf(&imapv2.ListData{Mailbox: "INBOX", Delim: '/'}, &imapv2.StatusData{
		NumMessages: &total, NumUnseen: &unseen,
	})
	if folder.Name != "Inbox" || folder.Total != 240 || folder.Unread != 12 {
		t.Fatalf("folder = %+v", folder)
	}
	empty := folderOf(&imapv2.ListData{Mailbox: "Sent", Delim: '/'}, &imapv2.StatusData{})
	if empty.Total != 0 || empty.Unread != 0 {
		t.Fatalf("empty counters = %+v", empty)
	}
}

func TestPlanSyncChoosesTheCheapestCompleteRead(t *testing.T) {
	selected := &imapv2.SelectData{UIDValidity: 10, UIDNext: 5, HighestModSeq: 99}
	stamp := time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)

	first := planSync(selected, mailbox.Marker{}, true)
	if !first.full || first.uids == nil {
		t.Fatalf("first pass = %+v", first)
	}
	validityChange := planSync(selected, mailbox.Marker{UIDValidity: 1, UIDNext: 5}, true)
	if !validityChange.full {
		t.Fatal("a UIDVALIDITY change must force a full pass")
	}
	condstore := planSync(selected, mailbox.Marker{UIDValidity: 10, ModSeq: 42}, true)
	if condstore.full || condstore.changedSince != 42 {
		t.Fatalf("condstore plan = %+v", condstore)
	}
	window := planSync(selected, mailbox.Marker{UIDValidity: 10, LastSync: stamp}, false)
	if window.full || !window.since.Equal(stamp) {
		t.Fatalf("time window plan = %+v", window)
	}
	incremental := planSync(selected, mailbox.Marker{UIDValidity: 10, UIDNext: 7}, false)
	if incremental.full || incremental.uids == nil {
		t.Fatalf("incremental plan = %+v", incremental)
	}
}

func TestUIDSetHelpers(t *testing.T) {
	all := allUIDs()
	if len(all) != 1 || all[0].Start != 1 || all[0].Stop != 0 {
		t.Fatalf("allUIDs = %+v", all)
	}
	above := aboveUID(9)
	if above[0].Start != 9 {
		t.Fatalf("aboveUID = %+v", above)
	}
	if got := aboveUID(0); got[0].Start != 1 {
		t.Fatalf("aboveUID(0) = %+v", got)
	}
}

func TestSummariesMapEnvelopeAndFlags(t *testing.T) {
	when := time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC)
	rows := summaries("Inbox", []*imapclient.FetchMessageBuffer{{
		UID:        7,
		RFC822Size: 512,
		Flags:      []imapv2.Flag{imapv2.FlagSeen},
		Envelope: &imapv2.Envelope{
			Date:    when,
			Subject: "тема",
			From:    []imapv2.Address{{Name: "Ivan", Mailbox: "ip", Host: "example.com"}},
			To:      []imapv2.Address{{Mailbox: "me", Host: "example.com"}},
		},
	}})
	if len(rows) != 1 {
		t.Fatalf("rows = %d", len(rows))
	}
	row := rows[0]
	if row.ServerID != "7" || row.Size != 512 || !row.IsRead || row.Folder != "Inbox" {
		t.Fatalf("row = %+v", row)
	}
	if row.Sender != "Ivan <ip@example.com>" {
		t.Fatalf("sender = %q", row.Sender)
	}
	if len(row.Recipients) != 1 || row.Recipients[0] != "me@example.com" {
		t.Fatalf("recipients = %v", row.Recipients)
	}
	if !row.Date.Equal(when) {
		t.Fatalf("date = %v", row.Date)
	}
	bare := summaries("Inbox", []*imapclient.FetchMessageBuffer{{UID: 8}})
	if bare[0].Sender != "" || !bare[0].Date.IsZero() {
		t.Fatalf("a message without an envelope = %+v", bare[0])
	}
}

func TestSenderOfWithoutName(t *testing.T) {
	envelope := &imapv2.Envelope{From: []imapv2.Address{{Mailbox: "hr", Host: "example.com"}}}
	if got := senderOf(envelope); got != "hr@example.com" {
		t.Fatalf("sender = %q", got)
	}
	if got := senderOf(&imapv2.Envelope{}); got != "" {
		t.Fatalf("empty sender = %q", got)
	}
}

func TestErrorsMapToExitCodes(t *testing.T) {
	refused := &imapv2.Error{Type: imapv2.StatusResponseTypeNo, Text: "no such mailbox"}
	if code := errs.Code(folderErr("Inbox", refused)); code != errs.CodeNotFound {
		t.Fatalf("folder NO code = %d", code)
	}
	if code := errs.Code(folderErr("Inbox", errors.New("broken pipe"))); code != errs.CodeUnreachable {
		t.Fatalf("broken connection code = %d", code)
	}
	settings := &config.IMAP{Host: "imap.example.com", Username: "user@example.com"}
	rejected := loginErr(settings, refused)
	if errs.Code(rejected) != errs.CodeAuth {
		t.Fatalf("rejected login code = %d", errs.Code(rejected))
	}
	if strings.Contains(rejected.Error(), "pa55word") {
		t.Fatalf("the secret leaked: %v", rejected)
	}
	if errs.Code(loginErr(settings, errors.New("dial tcp: refused"))) != errs.CodeUnreachable {
		t.Fatal("a dial failure is an unreachable server")
	}
}

func TestParsePortHelperStaysNumeric(t *testing.T) {
	if port := parsePort("993"); port != 993 {
		t.Fatalf("port = %d", port)
	}
}
