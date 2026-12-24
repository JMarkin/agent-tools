package cli

import (
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func (h *harness) checkSelection(format, body string, truncated bool) {
	h.t.Helper()
	out := h.stdoutText()
	if !utf8.ValidString(out) || !strings.HasSuffix(out, "\n") {
		h.t.Fatal("invalid UTF-8 or missing final LF")
	}
	for _, field := range []string{"ip@example.com", "me@example.com", "report.pdf", "subject"} {
		requireContains(h.t, out, field)
	}
	if strings.Contains(h.stderrText(), "note: body truncated") != truncated {
		h.t.Fatalf("unexpected truncation diagnostic: %q", h.stderrText())
	}
	if format == formatText {
		_, got, ok := strings.Cut(out, "\n\n")
		if !ok || got != strings.TrimRight(body, "\n")+"\n" {
			h.t.Fatalf("unexpected text body: %q", got)
		}
		return
	}
	var payload struct {
		Message struct {
			Body      string `json:"body_text"`
			Truncated *bool  `json:"truncated"`
			Converted bool   `json:"converted"`
		} `json:"message"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		h.t.Fatal(err)
	}
	m := payload.Message
	if m.Body != body || m.Truncated == nil || *m.Truncated != truncated || !m.Converted {
		h.t.Fatalf("unexpected message: %+v", m)
	}
	if format == formatJSONL && strings.Count(out, "\n") != 1 {
		h.t.Fatal("expected one JSONL record")
	}
}

func TestReadLinesLimits(t *testing.T) {
	for _, format := range []string{formatText, formatJSON, formatJSONL} {
		t.Run(format, func(t *testing.T) {
			h, msg := selectionFixture(t)
			const line = "ж<&\"\\😀"
			h.seedBody(msg, strings.Repeat("before", 1000)+"\n"+line+"\nafter", true)
			args := []string{msg.ShortID, "--lines=2", "-f", format}
			h.checkRead(0, args...)
			h.checkSelection(format, line+"\n", false)
			full := h.stdoutText()
			for _, budget := range []string{"0", "-1", strconv.Itoa(len(full))} {
				t.Setenv("JMMMAIL_BUDGET", budget)
				h.checkRead(0, append(args, "--body-bytes=0")...)
				h.checkSelection(format, line+"\n", false)
			}
			h.checkRead(0, append(args, "--body-bytes=7")...)
			prefix := strings.TrimSuffix(line, "😀")
			h.checkSelection(format, prefix, true)
			// Use the encoded prefix as the exact budget, including JSON escapes and LF.
			limit := h.stdout.Len()
			t.Setenv("JMMMAIL_BUDGET", strconv.Itoa(limit))
			h.checkRead(0, append(args, "--body-bytes=-1")...)
			h.checkSelection(format, prefix, true)
			if h.stdout.Len() > limit {
				t.Fatalf("response exceeds %d bytes", limit)
			}
			t.Setenv("JMMMAIL_BUDGET", strconv.Itoa(limit-1))
			h.checkRead(0, args...)
			h.checkSelection(format, strings.TrimSuffix(prefix, "\\"), true)
			if h.stdout.Len() >= limit {
				t.Fatal("budget ignored final LF")
			}
		})
	}
}

func TestReadLinesDefaultBodyLimit(t *testing.T) {
	h, msg := selectionFixture(t)
	body := strings.Repeat("x", 3999) + "ж"
	h.seedBody(msg, "skip\n"+body, true)
	h.checkRead(0, msg.ShortID, "--lines=2", "-f", "json")
	h.checkSelection(formatJSON, body[:3999], true)
	h.checkRead(0, msg.ShortID, "--lines=2", "-f", "json", "--body-bytes=-1")
	h.checkSelection(formatJSON, body, false)
}

func TestReadLinesRejectedOutput(t *testing.T) {
	h, msg := selectionFixture(t)
	useBackend(t, &stubBackend{mime: []byte(fetchedMIME)})
	for _, format := range []string{formatText, formatJSON, formatJSONL} {
		for _, budget := range []string{"invalid", "-2", "1"} {
			t.Setenv("JMMMAIL_BUDGET", budget)
			h.checkRead(3, msg.ShortID, "--lines=1", "--sync", "auto", "-f", format)
			h.checkUnfilled(msg)
		}
	}
	t.Setenv("JMMMAIL_BUDGET", "")
	h.checkRead(2, msg.ShortID, "--lines=2", "--sync", "auto")
	h.checkUnfilled(msg)
}

type failedOutput struct {
	called bool
	err    error
}

func (w *failedOutput) Write(p []byte) (int, error) {
	w.called = true
	return len(p) / 2, w.err
}

func TestReadLinesFailedWrite(t *testing.T) {
	for _, format := range []string{formatText, formatJSON, formatJSONL} {
		t.Run(format, func(t *testing.T) {
			h, msg := selectionFixture(t)
			useBackend(t, &stubBackend{mime: []byte(fetchedMIME)})
			args := []string{"read", msg.ShortID, "--lines=1", "--sync", "auto", "-f", format}
			for _, err := range []error{io.ErrClosedPipe, nil} {
				out := &failedOutput{err: err}
				if code := ExecuteArgs(args, out, &h.stderr); code != 1 || !out.called {
					t.Fatalf("expected stdout failure, code %d, wrote %t: %s", code, out.called, h.stderrText())
				}
				h.checkUnfilled(msg)
			}
		})
	}
}
