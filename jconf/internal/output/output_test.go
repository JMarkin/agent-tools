package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

func TestTextEndsWithOneNewline(t *testing.T) {
	var buf bytes.Buffer
	info, err := Render(&buf, Payload{Text: "a=b"}, Options{Format: Text})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if got := buf.String(); got != "a=b\n" {
		t.Fatalf("text = %q", got)
	}
	if info.Bytes != 4 || info.Tokens != 1 || info.Truncated {
		t.Fatalf("info = %+v", info)
	}
}

func TestJSONRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	if _, err := Render(&buf, Payload{Fields: map[string]any{"key": "hello"}}, Options{Format: JSON}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(buf.Bytes(), &fields); err != nil {
		t.Fatalf("json: %v (%q)", err, buf.String())
	}
	if fields["key"] != "hello" {
		t.Fatalf("key = %v", fields["key"])
	}
}

func TestUnknownFormatIsUsage(t *testing.T) {
	_, err := Render(&bytes.Buffer{}, Payload{Text: "x"}, Options{Format: "yaml"})
	if code := errs.CodeOf(err); code != errs.Usage {
		t.Fatalf("code = %d, want %d (%v)", code, errs.Usage, err)
	}
}

func TestTruncateKeepsWholeRunes(t *testing.T) {
	var buf bytes.Buffer
	payload := Payload{Text: strings.Repeat("ю", 200)}
	info, err := Render(&buf, payload, Options{Format: Text, MaxBytes: 80})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !info.Truncated {
		t.Fatal("expected truncation")
	}
	if !strings.Contains(buf.String(), "[truncated:") {
		t.Fatalf("no note: %q", buf.String())
	}
	if !utf8Valid(buf.Bytes()) {
		t.Fatalf("truncation split a rune: %q", buf.String())
	}
}

// utf8Valid reports whether b is valid UTF-8; the test keeps the boundary check honest.
func utf8Valid(b []byte) bool { return strings.ToValidUTF8(string(b), "\uFFFD") == string(b) }

func TestTinyCapEmitsOnlyTheNote(t *testing.T) {
	var buf bytes.Buffer
	info, err := Render(&buf, Payload{Text: strings.Repeat("x", 5000)}, Options{Format: Text, MaxBytes: 20})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !info.Truncated {
		t.Fatal("expected truncation")
	}
	if strings.Contains(buf.String(), "x") {
		t.Fatalf("cap not honored, got %d bytes: %q", buf.Len(), buf.String())
	}
	if !strings.Contains(buf.String(), "[truncated: kept 20 of 5001 bytes]") {
		t.Fatalf("no note: %q", buf.String())
	}
}
