package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mime"
	liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
)

const harnessConfig = `
default_account = "work"

[accounts.work]
protocol = "imap"
email = "user@example.com"
folders = ["Inbox", "Sent"]
cache_busy_timeout = "100ms"
sync_interval = "1ms"

[accounts.work.imap]
host = "imap.example.com"

[accounts.personal]
protocol = "imap"
email = "me@example.com"

[accounts.personal.imap]
host = "imap.example.com"
`

// harness is one isolated CLI run: temp config, temp cache home, seeded mail.
type harness struct {
	t      *testing.T
	stdout bytes.Buffer
	stderr bytes.Buffer
	cache  *cache.Cache
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(configPath, []byte(harnessConfig), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cacheHome := filepath.Join(dir, "cache")
	t.Setenv("JMMMAIL_CONFIG", configPath)
	t.Setenv("XDG_CACHE_HOME", cacheHome)
	t.Setenv("JMMMAIL_BUDGET", "")
	path := cache.DefaultPath("work")
	if err := seedCache(t, path); err != nil {
		t.Fatalf("seed cache: %v", err)
	}
	store, err := cache.Open(path, time.Second)
	if err != nil {
		t.Fatalf("open cache: %v", err)
	}
	h := &harness{t: t, cache: store}
	t.Cleanup(func() { _ = store.Close() })
	return h
}

// seedCache builds the schema through a write session, as the first sync would.
func seedCache(t *testing.T, path string) error {
	t.Helper()
	writer, err := cache.OpenWriter(t.Context(), path, time.Second)
	if err != nil {
		return err
	}
	return writer.Close()
}

// write runs one write session on the test's own cache file.
func (h *harness) write(fn func(*cache.Writer) error) {
	h.t.Helper()
	writer, err := cache.OpenWriter(h.t.Context(), h.cache.Path, time.Second)
	if err != nil {
		h.t.Fatalf("open writer: %v", err)
	}
	defer func() { _ = writer.Close() }()
	if err := fn(writer); err != nil {
		h.t.Fatalf("write: %v", err)
	}
}

// run executes one command with --sync never so no test touches the network;
// a test that needs another policy repeats --sync itself.
func (h *harness) run(args ...string) int {
	h.t.Helper()
	h.stdout.Reset()
	h.stderr.Reset()
	if !contains(args, "--sync") {
		args = append(args, "--sync", "never")
	}
	return ExecuteArgs(args, &h.stdout, &h.stderr)
}

func (h *harness) seed(serverID, folder, subject, sender string, when time.Time, isRead bool) cache.Message {
	h.t.Helper()
	msg := cache.Message{
		ServerID:   serverID,
		Folder:     folder,
		Subject:    subject,
		Sender:     sender,
		Recipients: []string{"me@example.com"},
		Date:       when,
		IsRead:     isRead,
		Size:       512,
		SyncedAt:   time.Now(),
	}
	var shortID string
	h.write(func(w *cache.Writer) error {
		var err error
		shortID, err = w.UpsertMessage(h.t.Context(), msg)
		return err
	})
	msg.ShortID = shortID
	return msg
}

// holdWriteLock blocks every later write command, as a running sync would.
func (h *harness) holdWriteLock() {
	h.t.Helper()
	writer, err := cache.OpenWriter(h.t.Context(), h.cache.Path, time.Second)
	if err != nil {
		h.t.Fatalf("hold write lock: %v", err)
	}
	h.t.Cleanup(func() { _ = writer.Close() })
}

func (h *harness) seedBody(msg cache.Message, body string, converted bool) {
	h.t.Helper()
	h.write(func(w *cache.Writer) error {
		return w.SetBody(h.t.Context(), msg.Folder, msg.ServerID, body, converted)
	})
}

func (h *harness) seedFolder(name string) {
	h.t.Helper()
	h.write(func(w *cache.Writer) error {
		return w.SaveFolder(h.t.Context(), cache.FolderState{Name: name, FullSyncDone: true})
	})
}

func (h *harness) stdoutText() string { return h.stdout.String() }
func (h *harness) stderrText() string { return h.stderr.String() }

func contains(args []string, flag string) bool {
	for _, arg := range args {
		if arg == flag {
			return true
		}
	}
	return false
}

func requireContains(t *testing.T, text, want string) {
	t.Helper()
	if !strings.Contains(text, want) {
		t.Fatalf("missing %q in:\n%s", want, text)
	}
}

func requireAbsent(t *testing.T, text, unwanted string) {
	t.Helper()
	if strings.Contains(text, unwanted) {
		t.Fatalf("unexpected %q in:\n%s", unwanted, text)
	}
}

func TestRunRejectsAnUnknownEnumValue(t *testing.T) {
	cases := []struct {
		name   string
		args   []string
		accept string
	}{
		{"sync", []string{"list", "--sync", "sometimes"}, "auto|never|force"},
		{"format", []string{"list", "-f", "xml"}, "text|json|jsonl"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.seed("1", "Inbox", "subject", "ip@example.com", time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)
			if code := ExecuteArgs(tc.args, &h.stdout, &h.stderr); code != int(liberrs.Usage) {
				t.Fatalf("code = %d, want the usage code: %s", code, h.stderrText())
			}
			requireContains(t, h.stderrText(), tc.accept)
			if h.stdoutText() != "" {
				t.Fatalf("a rejected flag must do no work: %q", h.stdoutText())
			}
		})
	}
}

// The --field value is an accepted contract: the search layer owns its rejection.
func TestSearchRejectsAnUnknownFieldDownstream(t *testing.T) {
	h := newHarness(t)
	h.seedFolder("Inbox")
	h.seed("1", "Inbox", "стенд", "ip@example.com", time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)

	if code := h.run("search", "стенд", "--field", "bogus"); code != errs.CodeConfig {
		t.Fatalf("code = %d, want %d: %s", code, errs.CodeConfig, h.stderrText())
	}
	requireContains(t, h.stderrText(), `unknown search field "bogus"`)
	if h.stdoutText() != "" {
		t.Fatalf("stdout must stay empty: %q", h.stdoutText())
	}
}

func TestListRendersTheRowContract(t *testing.T) {
	h := newHarness(t)
	h.seedFolder("Inbox")
	h.seed("1", "Inbox", "Re: стенд", "Ivan <ip@example.com>",
		time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)
	h.seed("2", "Inbox", "Форма", "hr@example.com",
		time.Date(2026, 11, 11, 18, 2, 0, 0, time.UTC), true)

	if code := h.run("list"); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	lines := strings.Split(strings.TrimSpace(h.stdoutText()), "\n")
	if len(lines) != 2 {
		t.Fatalf("rows = %d:\n%s", len(lines), h.stdoutText())
	}
	fields := strings.SplitN(lines[0], " ", 5)
	if len(fields) != 5 || len(fields[0]) != 7 || fields[1] != "2026-11-12T09:14" || fields[2] != "[u]" {
		t.Fatalf("row shape = %q", lines[0])
	}
	requireContains(t, lines[0], "Ivan <ip@example.com> Re: стенд")
	requireContains(t, lines[1], "[r]")
}

func TestListLimitAndFilters(t *testing.T) {
	h := newHarness(t)
	for i, sender := range []string{"ivan@example.com", "hr@example.com", "bot@example.com"} {
		h.seed(string(rune('a'+i)), "Inbox", "subject", sender,
			time.Date(2026, 11, 10+i, 10, 0, 0, 0, time.UTC), i > 0)
	}
	h.seed("z", "Sent", "sent subject", "me@example.com", time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC), true)

	if code := h.run("list", "--limit", "1"); code != errs.CodeOK {
		t.Fatalf("code = %d", code)
	}
	if got := strings.Count(h.stdoutText(), "\n"); got != 1 {
		t.Fatalf("rows = %d", got)
	}
	requireContains(t, h.stderrText(), "note: rows 1 (limit)")

	if code := h.run("list", "--unread"); code != errs.CodeOK {
		t.Fatalf("code = %d", code)
	}
	if got := strings.Count(h.stdoutText(), "\n"); got != 1 {
		t.Fatalf("unread rows = %d:\n%s", got, h.stdoutText())
	}

	if code := h.run("list", "--folder", "Sent"); code != errs.CodeOK {
		t.Fatalf("code = %d", code)
	}
	requireContains(t, h.stdoutText(), "sent subject")

	if code := h.run("list", "--from", "HR"); code != errs.CodeOK {
		t.Fatalf("code = %d", code)
	}
	if got := strings.Count(h.stdoutText(), "\n"); got != 1 {
		t.Fatalf("from rows = %d", got)
	}
}

// TestListDefaultLimitAndRowShape pins the text row contract and the 20-row default limit.
func TestListDefaultLimitAndRowShape(t *testing.T) {
	h := newHarness(t)
	newest := h.seed("1", "Inbox", "Re: стенд", "Ivan <ip@example.com>",
		time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)
	for i := range 25 {
		h.seed(strconv.Itoa(100+i), "Inbox", "bulk", "bot@example.com",
			time.Date(2026, 11, 1, 0, i, 0, 0, time.UTC), true)
	}

	if code := h.run("list"); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	lines := strings.Split(strings.TrimSuffix(h.stdoutText(), "\n"), "\n")
	if len(lines) != 20 {
		t.Fatalf("rows = %d, want the default limit of 20:\n%s", len(lines), h.stdoutText())
	}
	want := newest.ShortID + " 2026-11-12T09:14 [u] Ivan <ip@example.com> Re: стенд"
	if lines[0] != want {
		t.Errorf("first row = %q, want %q", lines[0], want)
	}
	requireContains(t, h.stderrText(), "note: rows 20 (limit)")
}

func TestListJsonAndJsonl(t *testing.T) {
	h := newHarness(t)
	h.seed("1", "Inbox", "тема", "Ivan <ip@example.com>", time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)

	if code := h.run("list", "-f", "json"); code != errs.CodeOK {
		t.Fatalf("code = %d", code)
	}
	for _, want := range []string{`"sync":"skipped: sync never"`, `"count":1`, `"short_id"`, `"subject":"тема"`} {
		requireContains(t, h.stdoutText(), want)
	}

	if code := h.run("list", "-f", "jsonl"); code != errs.CodeOK {
		t.Fatalf("code = %d", code)
	}
	if got := strings.Count(h.stdoutText(), "\n"); got != 1 {
		t.Fatalf("jsonl rows = %d", got)
	}
	requireAbsent(t, h.stdoutText(), `"count"`)
}

func TestReadShowsHeaderBodyAndNotes(t *testing.T) {
	h := newHarness(t)
	msg := h.seed("1", "Inbox", "Стенд", "Ivan <ip@example.com>", time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)
	h.seedBody(msg, "первая строка\nвторая строка", true)

	if code := h.run("read", msg.ShortID); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	out := h.stdoutText()
	for _, want := range []string{"id: " + msg.ShortID, "from: Ivan <ip@example.com>", "subject: Стенд", "первая строка"} {
		requireContains(t, out, want)
	}
	requireContains(t, h.stderrText(), "note: body converted from html")

	if code := h.run("read", msg.ShortID, "--body-bytes", "5"); code != errs.CodeOK {
		t.Fatalf("code = %d", code)
	}
	requireContains(t, h.stderrText(), "note: body truncated (5 bytes)")
	requireAbsent(t, h.stdoutText(), "вторая строка")
}

func TestReadBodyCutKeepsValidUTF8(t *testing.T) {
	h := newHarness(t)
	msg := h.seed("1", "Inbox", "тема", "ip@example.com", time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)
	// "привет" is two bytes per rune, so a 3-byte cap lands inside the second one.
	h.seedBody(msg, "привет мир", false)

	if code := h.run("read", msg.ShortID, "--body-bytes", "3"); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	if out := h.stdoutText(); !utf8.ValidString(out) {
		t.Fatalf("cut body is not valid UTF-8: %q", out)
	}
	requireContains(t, h.stdoutText(), "привет"[:2])
	requireAbsent(t, h.stdoutText(), "р")
}

func TestReadRejectsUnknownAndAmbiguousIDs(t *testing.T) {
	h := newHarness(t)
	msg := h.seed("1", "Inbox", "тема", "ip@example.com", time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)
	other := h.seed("2", "Inbox", "другая", "ip@example.com", time.Date(2026, 11, 11, 9, 14, 0, 0, time.UTC), false)
	// Plant a handle that shares the prefix, so ambiguity is not a hash accident.
	shared := msg.ShortID[:4]
	h.write(func(w *cache.Writer) error {
		_, err := w.DB.Exec("UPDATE messages SET short_id = ? WHERE id = ?", shared+"zzz", other.ServerID)
		return err
	})

	if code := h.run("read", "zzzzzzz"); code != errs.CodeNotFound {
		t.Fatalf("unknown id code = %d (stderr %s)", code, h.stderrText())
	}
	if code := h.run("read", shared); code != errs.CodeNotFound {
		t.Fatalf("ambiguous id code = %d", code)
	}
	requireContains(t, h.stderrText(), "ambiguous id")
	if code := h.run("read", msg.ShortID); code != errs.CodeOK {
		t.Fatalf("exact handle must win, code = %d", code)
	}
}

func TestReadWithoutCachedBodyStaysReadable(t *testing.T) {
	h := newHarness(t)
	msg := h.seed("1", "Inbox", "тема", "ip@example.com", time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)

	if code := h.run("read", msg.ShortID); code != errs.CodeOK {
		t.Fatalf("code = %d", code)
	}
	requireContains(t, h.stdoutText(), "subject: тема")
	requireContains(t, h.stderrText(), "note: body not cached")
}

func TestSearchFindsFieldsAndNotesUncachedBodies(t *testing.T) {
	h := newHarness(t)
	hit := h.seed("1", "Inbox", "планёрка", "ip@example.com", time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)
	h.seedBody(hit, "стенд согласован", false)
	noBody := h.seed("2", "Inbox", "стенд без тела", "hr@example.com", time.Date(2026, 11, 11, 9, 14, 0, 0, time.UTC), false)
	_ = noBody

	if code := h.run("search", "стенд"); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	requireContains(t, h.stdoutText(), hit.ShortID)
	requireContains(t, h.stderrText(), "note: body not cached for 1 matches")

	if code := h.run("search", "стенд", "--field", "body"); code != errs.CodeOK {
		t.Fatalf("code = %d", code)
	}
	if got := strings.Count(h.stdoutText(), "\n"); got != 1 {
		t.Fatalf("body-only rows = %d", got)
	}

	if code := h.run("search", "   "); code != errs.CodeConfig {
		t.Fatalf("empty query code = %d", code)
	}
}

func TestFoldersPrintsCounters(t *testing.T) {
	h := newHarness(t)
	h.seedFolder("Inbox")
	h.seedFolder("Sent")
	h.seed("1", "Inbox", "a", "ip@example.com", time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)
	h.seed("2", "Inbox", "b", "ip@example.com", time.Date(2026, 11, 11, 9, 14, 0, 0, time.UTC), true)

	if code := h.run("folders"); code != errs.CodeOK {
		t.Fatalf("code = %d", code)
	}
	requireContains(t, h.stdoutText(), "Inbox 1/2")
	requireContains(t, h.stdoutText(), "Sent 0/0")
}

func TestSnapJoinsCountersAndLatest(t *testing.T) {
	h := newHarness(t)
	h.seedFolder("Inbox")
	h.seed("1", "Inbox", "свежее", "ip@example.com", time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)

	if code := h.run("snap"); code != errs.CodeOK {
		t.Fatalf("code = %d", code)
	}
	out := h.stdoutText()
	requireContains(t, out, "unread: Inbox 1")
	requireContains(t, out, "--- latest")
	requireContains(t, out, "свежее")
	requireAbsent(t, out, "--- events")
}

func TestAccountSelectionAndUnknownName(t *testing.T) {
	h := newHarness(t)
	h.seedFolder("Inbox")

	// Never synced, so it must report that instead of work's folders.
	if code := h.run("folders", "-a", "personal"); code != errs.CodeNotFound {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	if h.stdoutText() != "" {
		t.Fatalf("a second account must use its own cache, got %q", h.stdoutText())
	}
	requireContains(t, h.stderrText(), "cache not synced")

	if code := h.run("folders", "-a", "absent"); code != errs.CodeConfig {
		t.Fatalf("unknown account code = %d", code)
	}
	requireContains(t, h.stderrText(), "unknown account")
}

func TestSyncForceSurfacesTheFailure(t *testing.T) {
	h := newHarness(t)
	t.Setenv("JMMMAIL_WORK_PASSWORD", "pa55word")
	if code := h.run("list", "--sync", "force"); code != errs.CodeUnreachable {
		t.Fatalf("code = %d (stderr %s)", code, h.stderrText())
	}
	requireAbsent(t, h.stderrText(), "pa55word")
}

func TestListNeedsNoPasswordWithSyncNever(t *testing.T) {
	old := notifyUpgrade
	t.Cleanup(func() { notifyUpgrade = old })
	notifyUpgrade = func(*cobra.Command) { t.Fatal("unexpected upgrade check") }
	h := newHarness(t)
	h.seed("1", "Inbox", "тема", "ip@example.com", time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)
	if code := h.run("list"); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
}

func TestAttachmentWritesRawBytesAndReportsBinary(t *testing.T) {
	h := newHarness(t)
	msg := h.seed("1", "Inbox", "тема", "ip@example.com", time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)
	raw := []byte("raw!")
	var digest string
	h.write(func(w *cache.Writer) error {
		if err := w.PutAttachment(h.t.Context(), cache.Attachment{
			MessageID: msg.ServerID, FileName: "data.bin", ContentType: "application/octet-stream", Size: 4,
		}); err != nil {
			return err
		}
		sum, _, err := w.SavePayload(raw)
		if err != nil {
			return err
		}
		digest = sum
		return w.PutAttachment(h.t.Context(), cache.Attachment{
			MessageID: msg.ServerID, FileName: "data.bin", ContentType: "application/octet-stream",
			Size: len(raw), Digest: digest,
		})
	})

	target := filepath.Join(t.TempDir(), "out.bin")
	if code := h.run("attachment", msg.ShortID, "data.bin", "--to", target); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	requireContains(t, h.stdoutText(), `"written_to"`)

	if code := h.run("attachment", msg.ShortID, "data.bin"); code != errs.CodeOK {
		t.Fatalf("code = %d", code)
	}
	requireContains(t, h.stdoutText(), `"convertible":false`)
	requireContains(t, h.stdoutText(), `"reason"`)

	if code := h.run("attachment", msg.ShortID, "absent.bin"); code != errs.CodeNotFound {
		t.Fatalf("absent attachment code = %d", code)
	}
}

// fetchedMIME is a plain-text message the fake backend answers for a cache miss.
const fetchedMIME = "Subject: тема\r\nFrom: ip@example.com\r\n\r\nтело из сети\r\n"

func TestReadsAnswerWhileWriterLocked(t *testing.T) {
	h := newHarness(t)
	h.seedFolder("Inbox")
	msg := h.seed("1", "Inbox", "планёрка", "ip@example.com",
		time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)
	h.seedBody(msg, "стенд согласован", false)
	h.holdWriteLock()

	cases := []struct {
		name string
		args []string
		want string
	}{
		{"read", []string{"read", msg.ShortID}, "стенд согласован"},
		{"list", []string{"list"}, msg.ShortID},
		{"search", []string{"search", "планёрка"}, msg.ShortID},
		{"folders", []string{"folders"}, "Inbox 1/1"},
		{"status", []string{"status"}, "account: work"},
	}
	for _, c := range cases {
		if code := h.run(c.args...); code != errs.CodeOK {
			t.Fatalf("%s code = %d, stderr = %s", c.name, code, h.stderrText())
		}
		requireContains(t, h.stdoutText(), c.want)
	}
}

func TestReadNotesBusyWrite(t *testing.T) {
	h := newHarness(t)
	msg := h.seed("1", "Inbox", "тема", "ip@example.com",
		time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)
	useBackend(t, &stubBackend{mime: []byte(fetchedMIME)})
	h.holdWriteLock()

	if code := h.run("read", msg.ShortID); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	requireContains(t, h.stdoutText(), "тело из сети")
	lines := strings.Split(strings.TrimRight(h.stderrText(), "\n"), "\n")
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "note: ") || !strings.Contains(lines[0], "cache busy") {
		t.Fatalf("want one busy note, stderr = %q", h.stderrText())
	}
}

func TestReadWithAutoSyncSkipsABusyCache(t *testing.T) {
	h := newHarness(t)
	h.seedFolder("Inbox")
	msg := h.seed("1", "Inbox", "планёрка", "ip@example.com",
		time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)
	h.seedBody(msg, "стенд согласован", false)
	useBackend(t, &stubBackend{mime: []byte(fetchedMIME)})
	h.holdWriteLock()

	if code := h.run("read", msg.ShortID, "--sync", "auto"); code != errs.CodeOK {
		t.Fatalf("a busy sync must not cost the cached answer: code = %d, stderr = %s",
			code, h.stderrText())
	}
	requireContains(t, h.stdoutText(), "стенд согласован")
	requireContains(t, h.stderrText(), "skipped: cache busy")
}

func TestReadLeavesCacheUnchanged(t *testing.T) {
	h := newHarness(t)
	h.seedFolder("Inbox")
	msg := h.seed("1", "Inbox", "планёрка", "ip@example.com",
		time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)
	h.seedBody(msg, "стенд согласован", false)

	beforeBytes, beforeNames := snapshotCache(t, h.cache.Path)
	for _, args := range [][]string{{"read", msg.ShortID}, {"list"}, {"search", "стенд"}} {
		if code := h.run(args...); code != errs.CodeOK {
			t.Fatalf("%v code = %d, stderr = %s", args, code, h.stderrText())
		}
	}
	afterBytes, afterNames := snapshotCache(t, h.cache.Path)
	if !bytes.Equal(beforeBytes, afterBytes) {
		t.Fatalf("read commands changed the cache file")
	}
	if beforeNames != afterNames {
		t.Fatalf("cache files = %q, want %q", afterNames, beforeNames)
	}
}

// snapshotCache is the data file plus the cache entries that carry state; sqlite
// may add or drop its -wal and -shm side files without a write.
func snapshotCache(t *testing.T, path string) (data []byte, names string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read cache file: %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("list cache dir: %v", err)
	}
	listed := make([]string, 0, len(entries))
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), "-wal") || strings.HasSuffix(entry.Name(), "-shm") {
			continue
		}
		listed = append(listed, entry.Name())
	}
	sort.Strings(listed)
	return data, strings.Join(listed, ",")
}

func TestBusyMessageIsScrubbed(t *testing.T) {
	h := newHarness(t)
	msg := h.seed("1", "Inbox", "тема", "ip@example.com",
		time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)
	useBackend(t, &stubBackend{mime: []byte(fetchedMIME)})
	h.holdWriteLock()

	// The holder pid is the only caller text a busy line carries, so registering
	// it proves the busy message passes through errs.Scrub.
	pid := strconv.Itoa(os.Getpid())
	errs.Register(pid)
	t.Cleanup(errs.ResetSecrets)

	if code := h.run("read", msg.ShortID); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	requireContains(t, h.stdoutText(), "тело из сети")
	stderr := h.stderrText()
	requireContains(t, stderr, "cache busy")
	requireAbsent(t, stderr, pid)
	if lines := strings.Split(strings.TrimRight(stderr, "\n"), "\n"); len(lines) != 1 {
		t.Fatalf("want one line, stderr = %q", stderr)
	}
}

// attachmentMIME is a message with one binary part, for the fetch-on-miss path.
const attachmentMIME = "Subject: тема\r\nFrom: ip@example.com\r\n" +
	"Content-Type: multipart/mixed; boundary=BB\r\n\r\n" +
	"--BB\r\nContent-Type: text/plain\r\n\r\nтело\r\n" +
	"--BB\r\nContent-Type: application/octet-stream\r\n" +
	"Content-Disposition: attachment; filename=\"data.bin\"\r\n" +
	"Content-Transfer-Encoding: base64\r\n\r\naGVsbG8=\r\n" +
	"--BB--\r\n"

func TestAttachmentSavesThePayloadItFetched(t *testing.T) {
	h := newHarness(t)
	msg := h.seed("1", "Inbox", "тема", "ip@example.com",
		time.Date(2026, 11, 12, 9, 14, 0, 0, time.UTC), false)
	t.Setenv("JMMMAIL_WORK_PASSWORD", "example-password")
	useBackend(t, &stubBackend{mime: []byte(attachmentMIME)})

	if code := h.run("attachment", msg.ShortID, "data.bin"); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	requireContains(t, h.stdoutText(), `"content_type":"application/octet-stream"`)
	requireContains(t, h.stdoutText(), `"size":5`)

	saved, err := h.cache.Attachment(h.t.Context(), msg.ServerID, "data.bin")
	if err != nil || saved == nil || saved.Digest == "" {
		t.Fatalf("attachment not saved: %+v, %v", saved, err)
	}
}

func selectionFixture(t *testing.T) (*harness, cache.Message) {
	t.Helper()
	h := newHarness(t)
	h.seedFolder("Inbox")
	// Keep the header outside the eager body window even on a forced sync.
	msg := h.seed("42", "Inbox", "subject", "ip@example.com", time.Unix(1, 0), false)
	h.write(func(w *cache.Writer) error {
		return w.PutAttachment(t.Context(), cache.Attachment{MessageID: msg.ServerID, FileName: "report.pdf", Size: 42})
	})
	return h, msg
}

func (h *harness) checkRead(want int, args ...string) {
	h.t.Helper()
	if code := h.run(append([]string{"read"}, args...)...); code != want {
		h.t.Fatalf("%v: code %d, want %d: %s", args, code, want, h.stderrText())
	}
	if want != 0 && h.stdout.Len() != 0 {
		h.t.Fatalf("unexpected payload: %q", h.stdoutText())
	}
}

func (h *harness) cachedMessage(msg cache.Message) *cache.Message {
	h.t.Helper()
	got, err := h.cache.Message(h.t.Context(), msg.Folder, msg.ServerID)
	if err != nil || got == nil {
		h.t.Fatalf("missing message: %v", err)
	}
	return got
}

func (h *harness) checkUnfilled(msg cache.Message) {
	h.t.Helper()
	got := h.cachedMessage(msg)
	if got.MIME != nil || got.BodyText != "" || got.Converted || got.IsRead {
		h.t.Fatal("unexpected cache mutation")
	}
}

func forbidMailConnection(t *testing.T) {
	t.Helper()
	old := connectHook
	t.Cleanup(func() { connectHook = old })
	connectHook = func(*config.Account, config.VaultConfig, bool, liblog.Logger) (mailbox.Backend, error) {
		t.Fatal("unexpected credential resolution or backend connection")
		return nil, nil
	}
}

func TestReadLinesValidationBeforeSync(t *testing.T) {
	h, msg := selectionFixture(t)
	forbidMailConnection(t)
	for _, flags := range [][]string{{"--lines="}, {"--lines", "0"}, {"--lines=3:2"}, {"--lines=1", "--lines", "2"}, {"--toc", "--section=A"}, {"--lines=1", "--toc"}, {"--section="}, {"--toc", "--toc"}, {"--section=A", "--section=A"}} {
		h.checkRead(2, append([]string{msg.ShortID, "--sync", "force"}, flags...)...)
	}
	root := newRoot(&h.stdout)
	for _, cmd := range root.Commands() {
		if (cmd.Flags().Lookup("lines") != nil) != (cmd.Name() == "read") {
			t.Errorf("unexpected --lines registration on %s", cmd.Name())
		}
	}
	for _, name := range []string{"toc", "section"} {
		if newReadCmd().Flags().Lookup(name) == nil {
			t.Errorf("missing --%s on read", name)
		}
	}
}

func TestReadLinesOffline(t *testing.T) {
	h, msg := selectionFixture(t)
	forbidMailConnection(t)
	old := notifyUpgrade
	t.Cleanup(func() { notifyUpgrade = old })
	notifyUpgrade = func(*cobra.Command) { t.Fatal("unexpected upgrade check") }
	h.checkRead(4, msg.ShortID, "--lines=1")
	h.seedBody(msg, "outside\ninside\n", false)
	h.checkRead(4, msg.ShortID, "--folder=Sent", "--lines=1")
	h.checkRead(2, msg.ShortID, "--lines=3")
	h.checkRead(0, msg.ShortID[:4], "--folder=Inbox", "--lines=2:")
	for _, s := range []string{msg.ShortID, "me@example.com", "report.pdf (42 B)", "inside"} {
		requireContains(t, h.stdoutText(), s)
	}
	requireAbsent(t, h.stdoutText(), "outside")
	h.checkRead(0, msg.ShortID, "--lines=:1", "--no-attachments")
	requireAbsent(t, h.stdoutText(), "report.pdf")
	requireContains(t, h.stdoutText(), "outside")
}

type selectionBackend struct {
	stubBackend
	fetchErr error
	syncErr  error
	fetches  int
	onFetch  func()
}

func (b *selectionBackend) Sync(context.Context, string, mailbox.Marker) ([]mailbox.Summary, error) {
	return nil, b.syncErr
}

func (b *selectionBackend) FetchMIME(context.Context, string, string) ([]byte, error) {
	b.fetches++
	if b.onFetch != nil {
		b.onFetch()
	}
	return b.mime, b.fetchErr
}

func TestReadLinesFetchFailures(t *testing.T) {
	for _, mode := range []string{syncAuto, syncForce} {
		t.Run(mode, func(t *testing.T) {
			h, msg := selectionFixture(t)
			b := &selectionBackend{fetchErr: errs.Auth("denied")}
			useBackend(t, b)
			args := []string{msg.ShortID, "--lines=1", "--sync", mode}
			h.checkRead(errs.CodeAuth, args...)
			b.fetchErr, b.mime = nil, []byte("malformed header\r\n\r\n")
			h.checkRead(1, args...)
			b.mime = []byte("From: ip@example.com\r\n\r\n")
			h.checkRead(4, args...)
			h.checkUnfilled(msg)
			if b.fetches != 3 {
				t.Fatalf("fetches = %d", b.fetches)
			}
		})
	}
}

func TestReadLinesSyncPolicyAndLegacyFallback(t *testing.T) {
	h, msg := selectionFixture(t)
	b := &selectionBackend{syncErr: errs.Unreachable("offline"), fetchErr: errs.Auth("denied")}
	useBackend(t, b)
	h.checkRead(errs.CodeUnreachable, msg.ShortID, "--lines=1", "--sync", "force")
	if b.fetches != 0 {
		t.Fatal("fetched after failed forced sync")
	}
	h.checkRead(errs.CodeAuth, msg.ShortID, "--lines=1", "--sync", "auto")
	requireContains(t, h.stderrText(), "skipped: unreachable")
	h.checkRead(0, msg.ShortID)
	requireContains(t, h.stderrText(), "body not cached")
	requireContains(t, h.stdoutText(), "subject: subject")
}

func TestReadLinesLazyHTML(t *testing.T) {
	h, msg := selectionFixture(t)
	raw := []byte("From: ip@example.com\r\nContent-Type: text/html\r\n\r\n<p>early</p><p>later</p>")
	parsed, err := mime.Parse(msg.ServerID, raw)
	if err != nil || !strings.Contains(parsed.BodyText, "\n") {
		t.Fatalf("invalid HTML fixture: %v", err)
	}
	b := &selectionBackend{stubBackend: stubBackend{mime: raw}}
	useBackend(t, b)
	last := strconv.Itoa(strings.Count(parsed.BodyText, "\n") + 1)
	h.checkRead(0, msg.ShortID, "--lines", last, "--body-bytes=3", "--sync", "auto")
	requireContains(t, h.stdoutText(), "\nlat\n")
	requireAbsent(t, h.stdoutText(), "early")
	requireContains(t, h.stderrText(), "note: body converted from html")
	got := h.cachedMessage(msg)
	if got.BodyText != parsed.BodyText || !got.Converted || !bytes.Equal(got.MIME, raw) || got.IsRead || b.fetches != 1 {
		t.Fatal("expected one fetch and complete converted message without read-state changes")
	}
	forbidMailConnection(t)
	h.checkRead(0, msg.ShortID, "--lines=1")
	requireContains(t, h.stdoutText(), "early")
}

func TestReadLinesBusySave(t *testing.T) {
	h, msg := selectionFixture(t)
	useBackend(t, &stubBackend{mime: []byte(fetchedMIME)})
	h.holdWriteLock()
	h.checkRead(0, msg.ShortID, "--lines=1", "--sync", "auto")
	requireContains(t, h.stdoutText(), "тело из сети")
	requireContains(t, h.stderrText(), "body not saved")
	h.checkUnfilled(msg)
}

func TestReadLinesUIDValidityChangesDuringFetch(t *testing.T) {
	h, msg := selectionFixture(t)
	state := cache.FolderState{Name: msg.Folder, FullSyncDone: true, Marker: mailbox.Marker{UIDValidity: 10}}
	h.write(func(w *cache.Writer) error { return w.SaveFolder(t.Context(), state) })
	b := &selectionBackend{stubBackend: stubBackend{mime: []byte(fetchedMIME)}}
	b.onFetch = func() {
		h.write(func(w *cache.Writer) error {
			if err := w.ClearFolder(t.Context(), msg.Folder); err != nil {
				return err
			}
			if _, err := w.UpsertMessage(t.Context(), msg); err != nil {
				return err
			}
			state.Marker.UIDValidity++
			return w.SaveFolder(t.Context(), state)
		})
	}
	useBackend(t, b)
	h.checkRead(0, msg.ShortID, "--lines=1", "--sync", "auto")
	requireContains(t, h.stdoutText(), "тело из сети")
	requireContains(t, h.stderrText(), "body not saved")
	h.checkUnfilled(msg)
}
