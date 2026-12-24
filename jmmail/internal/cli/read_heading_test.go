package cli

import "testing"

func TestReadHeadings(t *testing.T) {
	h, msg := selectionFixture(t)
	forbidMailConnection(t)
	h.checkRead(1, msg.ShortID, "--body-bytes=bad")
	h.checkRead(2, msg.ShortID, "--sync", "never", "--section")
	h.seedBody(msg, "# Start\nintro\n## Данные\nvalue\n### Nested\nmore\n## End\ntail", false)
	h.checkRead(0, msg.ShortID, "--toc")
	requireContains(t, h.stdoutText(), "3:6 ## Данные")
	requireAbsent(t, h.stdoutText(), "value")
	h.checkRead(0, msg.ShortID, "--section=Данные", "-f", "jsonl")
	requireContains(t, h.stdoutText(), "### Nested")
	requireAbsent(t, h.stdoutText(), "tail")
	h.checkRead(2, msg.ShortID, "--section=missing")
	h.seedBody(msg, "# A\n# A", false)
	h.checkRead(2, msg.ShortID, "--section=A")
	h.seedBody(msg, "Subject:\nordinary prose", false)
	h.checkRead(0, msg.ShortID, "--toc", "-f", "json")
	requireContains(t, h.stdoutText(), `"body_text":""`)
	h.seedBody(msg, "old converted body", true)
	h.checkRead(4, msg.ShortID, "--toc")
}

func TestReadHTMLHeadings(t *testing.T) {
	h, msg := selectionFixture(t)
	h.seedBody(msg, "old converted body", true)
	raw := []byte("From: ip@example.com\r\nContent-Type: text/html\r\n\r\n<h1 class='a'>Start</h1><p>one</p><H2>Sub <b>title</b></H2><p>two</p><h1>End</h1>")
	b := &selectionBackend{stubBackend: stubBackend{mime: raw}}
	useBackend(t, b)
	h.checkRead(0, msg.ShortID, "--toc", "--sync", "auto")
	requireContains(t, h.stdoutText(), "# Start")
	requireContains(t, h.stdoutText(), "## Sub title")
	requireAbsent(t, h.stdoutText(), "two")
	forbidMailConnection(t)
	h.checkRead(0, msg.ShortID, "--section=Start")
	requireContains(t, h.stdoutText(), "two")
	requireAbsent(t, h.stdoutText(), "# End")
	h.checkRead(0, msg.ShortID, "--lines=1")
	requireAbsent(t, h.stdoutText(), "# Start")
	if b.fetches != 1 {
		t.Fatal("unexpected refetch")
	}
}
