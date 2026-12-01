package mime

import (
	"strings"
	"testing"
)

const multipartMail = "From: Ivan Petrov <ip@example.com>\r\n" +
	"To: me@example.com, second@example.com\r\n" +
	"Subject: =?UTF-8?B?0KHRgtC10L3QtA==?=\r\n" +
	"Date: Thu, 12 Nov 2026 09:14:00 +0000\r\n" +
	"Content-Type: multipart/mixed; boundary=\"sep\"\r\n" +
	"\r\n" +
	"--sep\r\n" +
	"Content-Type: text/html; charset=utf-8\r\n" +
	"\r\n" +
	"<html><body><p>Привет</p><p>вторая строка</p></body></html>\r\n" +
	"--sep\r\n" +
	"Content-Type: application/pdf; name=\"report.pdf\"\r\n" +
	"\r\n" +
	"%PDF-1.4 fake\r\n" +
	"--sep--\r\n"

func TestParseMultipart(t *testing.T) {
	msg, err := Parse("server-id", []byte(multipartMail))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if msg.Subject != "Стенд" {
		t.Errorf("subject = %q, want decoded Стенд", msg.Subject)
	}
	if msg.Sender != "Ivan Petrov <ip@example.com>" {
		t.Errorf("sender = %q", msg.Sender)
	}
	if len(msg.Recipients) != 2 {
		t.Fatalf("recipients = %v", msg.Recipients)
	}
	if !msg.Converted {
		t.Error("html body must be reported as converted")
	}
	if !strings.Contains(msg.BodyText, "Привет") {
		t.Errorf("body = %q", msg.BodyText)
	}
	if len(msg.Attachments) != 1 || msg.Attachments[0].ContentType != "application/pdf" {
		t.Fatalf("attachments = %+v", msg.Attachments)
	}
	if msg.Date.IsZero() {
		t.Error("date not parsed")
	}
	if msg.Size != len(multipartMail) {
		t.Errorf("size = %d, want %d", msg.Size, len(multipartMail))
	}
}

func TestParsePlainText(t *testing.T) {
	raw := "From: hr@example.com\r\nSubject: Форма\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nзаполните форму\r\n"
	msg, err := Parse("id-1", []byte(raw))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if msg.Converted {
		t.Error("plain text must not be marked converted")
	}
	if strings.TrimSpace(msg.BodyText) != "заполните форму" {
		t.Errorf("body = %q", msg.BodyText)
	}
	if msg.Sender != "hr@example.com" {
		t.Errorf("sender = %q", msg.Sender)
	}
}

func TestParseRejectsGarbage(t *testing.T) {
	if _, err := Parse("id", []byte("not a message")); err == nil {
		t.Fatal("expected an error for a message without headers")
	}
}
