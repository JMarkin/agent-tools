package convert

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVisibleHeadingText(t *testing.T) {
	for raw, want := range map[string]string{
		`<h2><a href="https://example.org">Итоги</a></h2>`: "## Итоги",
		`<h1><img src="logo.png"></h1><h2>Новости</h2>`:    "## Новости",
	} {
		if got := HTMLWithHeadings(raw); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

func TestHTMLWithHeadings(t *testing.T) {
	raw := `<p>Intro</p><h2 class="title">One <b>two</b></h2><p>body</p><H6>Last</H6>`
	got := HTMLWithHeadings(raw)
	if !strings.Contains(got, "## One two") || !strings.Contains(got, "###### Last") || strings.Contains(got, "class=") {
		t.Fatal(got)
	}
	if strings.ReplaceAll(strings.ReplaceAll(got, "###### ", ""), "## ", "") != HTMLToText(raw) {
		t.Fatal("changed body layout")
	}
}

func TestHTMLToText(t *testing.T) {
	got := HTMLToText("  <p>Hello <b>world</b></p>\n")
	if strings.ContainsAny(got, "<>") {
		t.Fatalf("HTMLToText kept markup: %q", got)
	}
	if got != strings.TrimSpace(got) {
		t.Fatalf("HTMLToText result not trimmed: %q", got)
	}
	if !strings.Contains(got, "Hello world") {
		t.Fatalf("HTMLToText lost the text: %q", got)
	}
}

func TestAttachmentTextContentTypes(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		data        string
		want        string
	}{
		{"plain", "text/plain", "  hello there \n", "hello there"},
		{"plain-upper", "TEXT/PLAIN", "body", "body"},
		{"html", "text/html", "<p>hi <i>you</i></p>", "hi you"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			text, reason := Attachment([]byte(tc.data), tc.contentType, "file.txt")
			if reason != "" {
				t.Fatalf("unexpected reason: %q", reason)
			}
			if strings.TrimSpace(text) != tc.want {
				t.Fatalf("got %q, want %q", text, tc.want)
			}
		})
	}
}

// assertConverterOutcome accepts extracted text or the missing-converter reason.
func assertConverterOutcome(t *testing.T, binary, text, reason string) {
	t.Helper()
	if ConverterAvailable(binary) {
		if text == "" && reason == "" {
			t.Fatalf("%s available, but no text and no reason", binary)
		}
		return
	}
	if !strings.Contains(reason, "converter missing") || !strings.Contains(reason, binary) {
		t.Fatalf("%s missing, but reason %q does not name it", binary, reason)
	}
	if text != "" {
		t.Fatalf("%s missing, but text %q returned", binary, text)
	}
}

func TestAttachmentPDF(t *testing.T) {
	text, reason := Attachment([]byte("not a real pdf"), "application/pdf", "doc.pdf")
	assertConverterOutcome(t, "pdftotext", text, reason)
}

func TestAttachmentPandocFormats(t *testing.T) {
	tests := []struct{ contentType, fileName string }{
		{"application/vnd.openxmlformats-officedocument.wordprocessingml.document", "doc.docx"},
		{"application/msword", "doc.doc"},
		{"application/rtf", "doc.rtf"},
		{"application/octet-stream", "notes.md"},
	}
	for _, tc := range tests {
		t.Run(tc.fileName, func(t *testing.T) {
			text, reason := Attachment([]byte("payload"), tc.contentType, tc.fileName)
			assertConverterOutcome(t, "pandoc", text, reason)
		})
	}
}

func TestAttachmentNotConvertible(t *testing.T) {
	text, reason := Attachment([]byte{0x00, 0x01}, "application/octet-stream", "blob.bin")
	if text != "" {
		t.Fatalf("expected no text, got %q", text)
	}
	if !strings.Contains(reason, "not convertible") {
		t.Fatalf("reason %q missing the not convertible marker", reason)
	}
	if !strings.Contains(reason, "application/octet-stream") {
		t.Fatalf("reason %q missing the content type", reason)
	}
	if strings.Contains(reason, "exit status") || strings.Contains(reason, "converter missing") {
		t.Fatalf("reason %q should not mention a process outcome", reason)
	}
}

func TestPandocFormat(t *testing.T) {
	tests := []struct {
		fileName string
		want     string
	}{
		{"a.docx", "docx"},
		{"a.DOCX", "docx"},
		{"a.markdown", "markdown"},
		{"a.htm", "html"},
		{"a.bin", ""},
		{"nodot", ""},
		{"trailing.", ""},
	}
	for _, tc := range tests {
		if got := pandocFormat(tc.fileName); got != tc.want {
			t.Fatalf("pandocFormat(%q) = %q, want %q", tc.fileName, got, tc.want)
		}
	}
}

func TestConvertible(t *testing.T) {
	if !Convertible("report.docx") {
		t.Fatal("Convertible(x.docx) = false")
	}
	if Convertible("blob.bin") {
		t.Fatal("Convertible(x.bin) = true")
	}
}

func TestIsText(t *testing.T) {
	tests := []struct {
		contentType string
		want        bool
	}{
		{"text/plain", true},
		{"text/html", true},
		{"TEXT/HTML", true},
		{"text/csv", true},
		{"application/pdf", false},
		{"application/octet-stream", false},
		{"", false},
	}
	for _, tc := range tests {
		if got := IsText(tc.contentType); got != tc.want {
			t.Fatalf("IsText(%q) = %v, want %v", tc.contentType, got, tc.want)
		}
	}
}

func TestFileDelegatesToAttachment(t *testing.T) {
	tests := []struct{ contentType, fileName string }{
		{"text/plain", "a.txt"},
		{"text/html", "a.html"},
		{"application/pdf", "a.pdf"},
		{"application/octet-stream", "a.bin"},
	}
	for _, tc := range tests {
		t.Run(tc.fileName, func(t *testing.T) {
			wantText, wantReason := Attachment([]byte("<p>x</p>"), tc.contentType, tc.fileName)
			text, reason := File([]byte("<p>x</p>"), tc.contentType, tc.fileName)
			if text != wantText || reason != wantReason {
				t.Fatalf("File = (%q, %q), Attachment = (%q, %q)", text, reason, wantText, wantReason)
			}
		})
	}
}

func TestMissingConverter(t *testing.T) {
	err := MissingConverter("pdftotext")
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "converter missing: pdftotext") {
		t.Fatalf("unexpected message: %q", err.Error())
	}
}

// writeScript plants an executable stub so converter paths run without real tools.
func writeScript(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil { // #nosec G306 — stub must be executable
		t.Fatalf("write %s: %v", name, err)
	}
}

func TestRunConverterWithStubBinary(t *testing.T) {
	dir := t.TempDir()
	writeScript(t, dir, "fakeok", "#!/bin/sh\ncat\n")
	writeScript(t, dir, "fakefail", "#!/bin/sh\nexit 3\n")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	text, reason := runConverter("fakeok", []string{"x"}, []byte("  payload \n"))
	if reason != "" || text != "payload" {
		t.Fatalf("stub success = (%q, %q), want (payload, \"\")", text, reason)
	}

	text, reason = runConverter("fakefail", []string{"x"}, []byte("payload"))
	if text != "" {
		t.Fatalf("failing stub returned text %q", text)
	}
	if !strings.Contains(reason, "fakefail failed") {
		t.Fatalf("failing stub reason = %q", reason)
	}
}

func TestConverterAvailable(t *testing.T) {
	if ConverterAvailable("definitely-not-a-real-binary-9f3a1") {
		t.Fatal("bogus binary reported as available")
	}
}
