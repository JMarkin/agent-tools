package mime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const multipartFixture = "From: Ivan <ip@example.com>\r\n" +
	"Subject: =?UTF-8?B?0KHRgtC10L3QtA==?=\r\n" +
	"Content-Type: multipart/mixed; boundary=BB\r\n\r\n" +
	"--BB\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nтело письма\r\n" +
	"--BB\r\nContent-Type: application/pdf; name=\"report.pdf\"\r\n" +
	"Content-Disposition: attachment; filename=\"report.pdf\"\r\n" +
	"Content-Transfer-Encoding: base64\r\n\r\nJVBERi0xLjQ=\r\n" +
	"--BB--\r\n"

func TestParseReadsAttachmentNames(t *testing.T) {
	msg, err := Parse("1", []byte(multipartFixture))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if msg.Subject != "Стенд" {
		t.Fatalf("subject = %q", msg.Subject)
	}
	if msg.BodyText != "тело письма" {
		t.Fatalf("body = %q", msg.BodyText)
	}
	if len(msg.Attachments) != 1 || msg.Attachments[0].FileName != "report.pdf" {
		t.Fatalf("attachments = %+v", msg.Attachments)
	}
	if msg.Attachments[0].ContentType != "application/pdf" {
		t.Fatalf("content type = %q", msg.Attachments[0].ContentType)
	}
}

func TestPartReturnsAttachmentBytes(t *testing.T) {
	payload, contentType, err := Part([]byte(multipartFixture), "report.pdf")
	if err != nil {
		t.Fatalf("part: %v", err)
	}
	if contentType != "application/pdf" {
		t.Fatalf("content type = %q", contentType)
	}
	if !strings.HasPrefix(string(payload), "%PDF") {
		t.Fatalf("payload = %q", payload)
	}
}

func TestPartRejectsUnknownName(t *testing.T) {
	if _, _, err := Part([]byte(multipartFixture), "absent.txt"); err == nil {
		t.Fatal("expected a not-found error")
	}
	if _, _, err := Part([]byte("not a message"), "report.pdf"); err == nil {
		t.Fatal("expected a parse error")
	}
}

func TestPartReturnsADispositionedTextAttachment(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "attachments.eml"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	payload, contentType, err := Part(raw, "report.csv")
	if err != nil {
		t.Fatalf("part: %v", err)
	}
	if contentType != "text/csv" {
		t.Fatalf("content type = %q", contentType)
	}
	if !strings.Contains(string(payload), "id,total\n1,42") {
		t.Fatalf("payload = %q", payload)
	}
	if _, kind, err := Part(raw, "invite.ics"); err != nil || kind != "text/calendar" {
		t.Fatalf("calendar attachment = %q (%v)", kind, err)
	}
}

func TestPartReturnsAMultipartAttachment(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "multipart-attachment.eml"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	payload, contentType, err := Part(raw, "forwarded.eml")
	if err != nil {
		t.Fatalf("part: %v", err)
	}
	if contentType != "multipart/alternative" {
		t.Fatalf("content type = %q", contentType)
	}
	if !strings.Contains(string(payload), "inner plain text") {
		t.Fatalf("payload = %q", payload)
	}
}

func TestSplitAddressesKeepsNames(t *testing.T) {
	got := splitAddresses("Ivan Petrov <ip@example.com>, hr@example.com")
	if len(got) != 2 || got[0] != "Ivan Petrov <ip@example.com>" {
		t.Fatalf("addresses = %v", got)
	}
	if empty := splitAddresses(""); empty != nil {
		t.Fatalf("empty addresses = %v", empty)
	}
}
