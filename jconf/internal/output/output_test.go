package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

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
	if !strings.Contains(buf.String(), "[truncated: kept 0 of 5001 bytes]") {
		t.Fatalf("no note: %q", buf.String())
	}
	if info.Bytes != 0 {
		t.Fatalf("info.Bytes = %d, want 0 kept", info.Bytes)
	}
}

// structured parses a document the way an agent's parser would; a failure here
// is the whole defect this feature fixes.
func structuredOut(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("output does not parse: %v (%q)", err, buf.String())
	}
	return doc
}

func TestJSONOverBudgetStaysValid(t *testing.T) {
	rows := make([]any, 60)
	for i := range rows {
		rows[i] = strings.Repeat("row-value-", 4)
	}
	var buf bytes.Buffer
	info, err := Render(&buf, Payload{Fields: map[string]any{"rows": rows, "total": len(rows)}}, Options{Format: JSON, MaxBytes: 300})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	doc := structuredOut(t, &buf)
	notice, ok := doc["truncated"].(map[string]any)
	if !ok {
		t.Fatalf("no truncation notice: %q", buf.String())
	}
	if !info.Truncated || info.Bytes != buf.Len()-1 {
		t.Fatalf("info = %+v, written = %d", info, buf.Len())
	}
	if kept := int(notice["kept_bytes"].(float64)); kept != buf.Len()-1 {
		t.Fatalf("kept_bytes = %d, want %d", kept, buf.Len()-1)
	}
	if original := int(notice["original_bytes"].(float64)); original <= 300 {
		t.Fatalf("original_bytes = %d, want the untrimmed size", original)
	}
	if buf.Len() > 300 {
		t.Fatalf("budget exceeded: %d bytes", buf.Len())
	}
	if doc["total"] == nil {
		t.Fatal("a small top-level value was dropped before the big array")
	}
}

func TestJSONBudgetInsideMultiByteStaysValid(t *testing.T) {
	rows := make([]any, 40)
	for i := range rows {
		rows[i] = strings.Repeat("ю", 30)
	}
	var buf bytes.Buffer
	if _, err := Render(&buf, Payload{Fields: map[string]any{"rows": rows}}, Options{Format: JSON, MaxBytes: 121}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	structuredOut(t, &buf)
	if !utf8Valid(buf.Bytes()) {
		t.Fatalf("truncation split a rune: %q", buf.String())
	}
	if buf.Len() > 121 {
		t.Fatalf("budget exceeded: %d bytes", buf.Len())
	}
}

func TestJSONAtExactBudgetIsNotTruncated(t *testing.T) {
	payload := Payload{Fields: map[string]any{"key": strings.Repeat("v", 40)}}
	var whole bytes.Buffer
	if _, err := Render(&whole, payload, Options{Format: JSON}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	var buf bytes.Buffer
	info, err := Render(&buf, payload, Options{Format: JSON, MaxBytes: whole.Len()})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if info.Truncated || buf.String() != whole.String() {
		t.Fatalf("exact budget trimmed output: %q", buf.String())
	}
}

func TestJSONTooSmallBudgetIsUsage(t *testing.T) {
	var buf bytes.Buffer
	_, err := Render(&buf, Payload{Fields: map[string]any{"key": "value"}}, Options{Format: JSON, MaxBytes: 5})
	if code := errs.CodeOf(err); code != errs.Usage {
		t.Fatalf("code = %d, want %d (%v)", code, errs.Usage, err)
	}
	if buf.Len() != 0 {
		t.Fatalf("wrote %q, want nothing", buf.String())
	}
	if !strings.Contains(err.Error(), "use at least") {
		t.Fatalf("hint does not name a budget: %v", err)
	}
}

func TestJSONMarkerReplacesOversizedString(t *testing.T) {
	body := strings.Repeat("x", 4000)
	var buf bytes.Buffer
	if _, err := Render(&buf, Payload{Fields: map[string]any{"body": body}}, Options{Format: JSON, MaxBytes: 200}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	doc := structuredOut(t, &buf)
	marker, ok := doc["body"].(map[string]any)
	if !ok {
		t.Fatalf("body not replaced by a marker: %q", buf.String())
	}
	if got := int(marker["truncated_bytes"].(float64)); got != len(body) {
		t.Fatalf("truncated_bytes = %d, want %d", got, len(body))
	}
}

func TestJSONLOverBudgetEachLineParses(t *testing.T) {
	rows := make([]any, 30)
	for i := range rows {
		rows[i] = strings.Repeat("z", 20)
	}
	var buf bytes.Buffer
	if _, err := Render(&buf, Payload{Fields: map[string]any{"rows": rows}}, Options{Format: JSONL, MaxBytes: 150}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	for _, line := range strings.Split(strings.TrimRight(buf.String(), "\n"), "\n") {
		var doc map[string]any
		if err := json.Unmarshal([]byte(line), &doc); err != nil {
			t.Fatalf("jsonl line does not parse: %v (%q)", err, line)
		}
	}
}

func TestTextRetainedCountExcludesTheNote(t *testing.T) {
	var buf bytes.Buffer
	info, err := Render(&buf, Payload{Text: strings.Repeat("ю", 200)}, Options{Format: Text, MaxBytes: 80})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	body, _, found := strings.Cut(buf.String(), "\n[truncated:")
	if !found {
		t.Fatalf("no note: %q", buf.String())
	}
	if info.Bytes != len(body) {
		t.Fatalf("info.Bytes = %d, payload kept = %d", info.Bytes, len(body))
	}
}

func TestProtectedPageTags(t *testing.T) {
	for _, format := range []string{Text, JSON, JSONL} {
		var buf bytes.Buffer
		p := Payload{Text: strings.Repeat("ж", 300), Fields: map[string]any{"body": strings.Repeat("ж", 300)}, Tags: []string{":stale", ":error:403"}}
		info, err := Render(&buf, p, Options{Format: format, MaxBytes: 180})
		if err != nil || !info.Truncated || buf.Len() > 180 || !utf8.Valid(buf.Bytes()) {
			t.Fatal(info, err)
		}
		for _, tag := range []string{":stale", ":error:403", ":truncated"} {
			if !strings.Contains(buf.String(), tag) {
				t.Error(buf.String())
			}
		}
		buf.Reset()
		if _, err := Render(&buf, p, Options{Format: format, MaxBytes: 2}); err == nil || buf.Len() != 0 {
			t.Fatal("unsafe truncation")
		}
	}
}

func TestPageStatusDigitTransition(t *testing.T) {
	for _, path := range []string{"", "/tmp/page.md"} {
		p := Payload{Tags: []string{":stale", ":error:403", ":partial"}}
		status := "tags=:stale :error:403 :partial :truncated"
		if path != "" {
			p.RequirePath = true
			p.Fields = map[string]any{"path": path}
			p.Text = "path=" + path + "\n"
			status += "\npath=" + path
		}
		p.Header = strings.Repeat("x", 995-len("tags=:stale :error:403 :partial\n")-len(p.Text)-1) + "\n"
		var buf bytes.Buffer
		budget := len(status) + len(noteOf(995, 995))
		_, err := Render(&buf, p, Options{Format: Text, MaxBytes: budget})
		if errs.CodeOf(err) != errs.Usage || buf.Len() != 0 {
			t.Errorf("budget %d: %v, %q", budget, err, buf.String())
		}
		buf.Reset()
		info, err := Render(&buf, p, Options{Format: Text, MaxBytes: budget + 2})
		if err != nil || !info.Truncated || !strings.HasPrefix(buf.String(), status+"\n") || buf.Len() > budget+2 {
			t.Errorf("budget %d: %v, %q", budget+2, err, buf.String())
		}
	}
}
