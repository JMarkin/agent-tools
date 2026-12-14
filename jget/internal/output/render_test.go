package output

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

func sample() Envelope {
	byline := "A. Writer"
	return Envelope{
		Schema:         Schema,
		URL:            "https://example.com/a",
		FinalURL:       "https://example.com/a/",
		Status:         200,
		ContentType:    "text/html; charset=utf-8",
		ResolvedMode:   ModeStatic,
		Provider:       "generic",
		Classification: "content",
		Title:          "Example",
		Byline:         &byline,
		Markdown:       "# Example\nbody\n",
		Tokens:         4,
		Cache:          CacheRevalidated,
		Warnings:       []string{"provider twitter failed: 404"},
		Guard:          &GuardReport{Ingest: []Finding{{Severity: "warn", Rule: "hidden-text", Excerpt: "ignore previous"}}},
		FetchedAt:      time.Date(2026, 11, 14, 21, 38, 0, 123_000_000, time.UTC),
		ElapsedMS:      214,
	}
}

func TestWriteJSONEnvelope(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	if err := WriteJSON(&buf, sample()); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	want := []string{
		"schema", "url", "final_url", "status", "content_type", "resolved_mode",
		"provider", "classification", "title", "byline", "markdown", "tokens",
		"truncated", "cache", "warnings", "guard", "fetched_at", "elapsed_ms",
	}
	for _, key := range want {
		if _, ok := got[key]; !ok {
			t.Fatalf("envelope misses %q: %v", key, got)
		}
	}
	if got["fetched_at"] != "2026-11-14T21:38:00.123Z" {
		t.Fatalf("fetched_at = %v, want millisecond RFC3339", got["fetched_at"])
	}
	if got["schema"] != float64(Schema) {
		t.Fatalf("schema = %v", got["schema"])
	}
}

func TestWriteJSONLines(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	if err := WriteJSONLines(&buf, []Envelope{sample(), sample()}); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2", len(lines))
	}
	for _, line := range lines {
		var env Envelope
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			t.Fatalf("line is not an envelope: %v", err)
		}
	}
}

func TestWriteMarkdownFrontMatter(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	if err := WriteMarkdown(&buf, sample(), true); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	if !strings.HasPrefix(got, "---\nurl: \"https://example.com/a\"\ntitle: \"Example\"\n") {
		t.Fatalf("unexpected front matter:\n%s", got)
	}
	for _, want := range []string{"resolved_mode: static", "provider: generic", "tokens: 4", "truncated: false"} {
		if !strings.Contains(got, want) {
			t.Fatalf("front matter misses %q:\n%s", want, got)
		}
	}
	if !strings.HasSuffix(got, "# Example\nbody\n") {
		t.Fatalf("payload missing or altered:\n%s", got)
	}
}

func TestWriteMarkdownWithoutMeta(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	if err := WriteMarkdown(&buf, sample(), false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "---") {
		t.Fatalf("front matter leaked:\n%s", buf.String())
	}
}

func TestFrontMatterEscapesQuotes(t *testing.T) {
	t.Parallel()
	env := sample()
	env.Title = `say "hi"` + "\n" + `now`
	var buf bytes.Buffer
	if err := WriteMarkdown(&buf, env, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `title: "say \"hi\"\nnow"`) {
		t.Fatalf("title not escaped:\n%s", buf.String())
	}
}

func TestNoticeFormat(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	NewDiagnostics(&buf, "never", false).Notice("warn", "provider %s failed: %d", "x", 404)
	if got, want := buf.String(), "jget: warn: provider x failed: 404\n"; got != want {
		t.Fatalf("Notice = %q, want %q", got, want)
	}
}

func TestNoticeInfoNeedsVerbose(t *testing.T) {
	t.Parallel()
	var quiet bytes.Buffer
	NewDiagnostics(&quiet, "never", false).Notice("info", "Safari read failed (operation not permitted)")
	if quiet.String() != "" {
		t.Fatalf("info without verbose = %q, want nothing", quiet.String())
	}
	var loud bytes.Buffer
	NewDiagnostics(&loud, "never", true).Notice("info", "Safari read failed (operation not permitted)")
	if got, want := loud.String(), "jget: info: Safari read failed (operation not permitted)\n"; got != want {
		t.Fatalf("info with verbose = %q, want %q", got, want)
	}
	var warn bytes.Buffer
	NewDiagnostics(&warn, "never", false).Notice("warn", "corrupt store")
	if got, want := warn.String(), "jget: warn: corrupt store\n"; got != want {
		t.Fatalf("warn without verbose = %q, want %q", got, want)
	}
}

func TestNoticeColor(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		color string
		level string
		want  string
	}{
		{"never", "never", "warn", "jget: warn: msg\n"},
		{"always warns", "always", "warn", "jget: \x1b[33mwarn\x1b[0m: msg\n"},
		{"always errors", "always", "error", "jget: \x1b[31merror\x1b[0m: msg\n"},
		{"auto on a non-tty buffer", "auto", "warn", "jget: warn: msg\n"},
		{"unknown mode is auto", "bogus", "warn", "jget: warn: msg\n"},
		{"unknown level stays plain", "always", "debug", "jget: debug: msg\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			NewDiagnostics(&buf, tt.color, false).Notice(tt.level, "msg")
			if got := buf.String(); got != tt.want {
				t.Fatalf("Notice = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAlwaysColorsAnyStream(t *testing.T) {
	t.Parallel()
	f, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	NewDiagnostics(f, "always", false).Notice("warn", "msg")
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	if want := "jget: \x1b[33mwarn\x1b[0m: msg\n"; string(got) != want {
		t.Fatalf("Notice = %q, want %q", got, want)
	}
}

func TestAutoColorsOnlyACharDevice(t *testing.T) {
	t.Parallel()
	// /dev/null is a char device, the closest stand-in for a terminal here.
	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = devNull.Close() })
	if !NewDiagnostics(devNull, "auto", false).ansi() {
		t.Fatal("auto should color a char device")
	}
	if NewDiagnostics(&bytes.Buffer{}, "auto", false).ansi() {
		t.Fatal("auto should not color a buffer")
	}
	if NewDiagnostics(devNull, "never", false).ansi() {
		t.Fatal("never should not color a char device")
	}
}

func TestGuardReportEmpty(t *testing.T) {
	t.Parallel()
	if !(GuardReport{}).Empty() {
		t.Fatal("zero report should be empty")
	}
	if (GuardReport{Ingest: []Finding{{}}}).Empty() {
		t.Fatal("report with a finding should not be empty")
	}
}

// TestNoticeScrubsARegisteredSecret covers FR-014: a resolved credential never
// reaches the diagnostic stream, which no budget limits.
func TestNoticeScrubsARegisteredSecret(t *testing.T) {
	t.Parallel()
	liberrs.ResetSecrets()
	t.Cleanup(liberrs.ResetSecrets)
	liberrs.Register("ghp_supersecretvalue")

	var buf bytes.Buffer
	NewDiagnostics(&buf, "never", false).Notice("warn", "login failed with ghp_supersecretvalue")
	if strings.Contains(buf.String(), "ghp_supersecretvalue") {
		t.Fatalf("notice = %q, the secret survived", buf.String())
	}
}
