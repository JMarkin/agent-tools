package cli

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
)

// untouchedBackend fails the test as soon as a command reaches the mailbox:
// the conversation answer is cache-only, so the backend is never needed.
type untouchedBackend struct {
	t    *testing.T
	used string
}

func (b *untouchedBackend) Folders(context.Context) ([]mailbox.Folder, error) {
	b.used = "Folders"
	b.t.Errorf("conversation touched the backend: %s", b.used)
	return nil, nil
}

func (b *untouchedBackend) Sync(context.Context, string, mailbox.Marker) ([]mailbox.Summary, error) {
	b.used = "Sync"
	b.t.Errorf("conversation touched the backend: %s", b.used)
	return nil, nil
}

func (b *untouchedBackend) FetchMIME(context.Context, string, string) ([]byte, error) {
	b.used = "FetchMIME"
	b.t.Errorf("conversation touched the backend: %s", b.used)
	return nil, nil
}

// thread is one fixture message plus the identity links a sync captures.
type thread struct {
	serverID       string
	folder         string
	subject        string
	conversationID string
	messageID      string
	inReplyTo      string
	day            int
}

// seedThread caches one message with its conversation identity.
func (h *harness) seedThread(item thread) cache.Message {
	h.t.Helper()
	msg := cache.Message{
		ServerID:       item.serverID,
		Folder:         item.folder,
		Subject:        item.subject,
		Sender:         "alice@example.com",
		Recipients:     []string{"me@example.com"},
		Date:           time.Date(2026, 1, item.day, 9, 0, 0, 0, time.UTC),
		Size:           512,
		SyncedAt:       time.Now(),
		ConversationID: item.conversationID,
		MessageID:      item.messageID,
		InReplyTo:      item.inReplyTo,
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

// chain stores an IMAP-style A <- B <- C reply chain; B lives in another folder,
// so a complete group has to cross folders.
func chain(h *harness) (a, b, c cache.Message) {
	a = h.seedThread(thread{serverID: "1", folder: "Inbox", subject: "invoice 2026-01",
		messageID: "<a@example.com>", day: 10})
	b = h.seedThread(thread{serverID: "2", folder: "Sent", subject: "Re: invoice 2026-01",
		messageID: "<b@example.com>", inReplyTo: "<a@example.com>", day: 11})
	c = h.seedThread(thread{serverID: "3", folder: "Inbox", subject: "Re: invoice 2026-01",
		messageID: "<c@example.com>", inReplyTo: "<b@example.com>", day: 12})
	return a, b, c
}

// TestConversationChainAnswersTheSameFromEveryMessage pins connectivity-based
// grouping: the middle and the deepest message resolve to one member set.
func TestConversationChainAnswersTheSameFromEveryMessage(t *testing.T) {
	h := newHarness(t)
	a, b, c := chain(h)
	useBackend(t, &untouchedBackend{t: t})

	answers := make([]string, 0, 3)
	for _, msg := range []cache.Message{a, b, c} {
		if code := h.run("conversation", msg.ShortID); code != errs.CodeOK {
			t.Fatalf("code = %d for %s, stderr = %s", code, msg.ShortID, h.stderrText())
		}
		answers = append(answers, h.stdoutText())
	}
	for i, out := range answers {
		if out != answers[0] {
			t.Fatalf("answer %d differs:\n%s\n--- want ---\n%s", i, out, answers[0])
		}
	}
	lines := strings.Split(strings.TrimSuffix(answers[0], "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("lines = %d:\n%s", len(lines), answers[0])
	}
	want := "conversation 3 members, omitted:0, fallback:false, resync_required:false"
	if lines[0] != want {
		t.Fatalf("summary = %q, want %q", lines[0], want)
	}
	for i, msg := range []cache.Message{a, b, c} {
		if !strings.HasPrefix(lines[i+1], msg.ShortID+"  "+msg.Folder+"  ") {
			t.Fatalf("member %d = %q, want %s from %s first", i, lines[i+1], msg.ShortID, msg.Folder)
		}
	}
	requireContains(t, lines[3], "alice@example.com  2026-01-12T09:00")
	requireAbsent(t, h.stderrText(), "note:")
}

func TestConversationUsesTheSharedConversationID(t *testing.T) {
	h := newHarness(t)
	inbox := h.seedThread(thread{serverID: "1", folder: "Inbox", subject: "стенд",
		conversationID: "AAQkAGU2", messageID: "<a@example.com>", day: 10})
	sent := h.seedThread(thread{serverID: "2", folder: "Sent", subject: "Re: стенд",
		conversationID: "AAQkAGU2", messageID: "<other@example.com>", day: 11})
	h.seedThread(thread{serverID: "3", folder: "Inbox", subject: "unrelated",
		conversationID: "AAQkOTHER", day: 12})

	if code := h.run("conversation", inbox.ShortID); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	requireContains(t, h.stdoutText(), "conversation 2 members, omitted:0, fallback:false")
	requireContains(t, h.stdoutText(), inbox.ShortID)
	requireContains(t, h.stdoutText(), sent.ShortID)
	requireAbsent(t, h.stdoutText(), "unrelated")
}

func TestConversationFallsBackForAnUnlinkedMessage(t *testing.T) {
	h := newHarness(t)
	lonely := h.seedThread(thread{serverID: "1", folder: "Inbox", subject: "одиночное", day: 10})

	if code := h.run("conversation", lonely.ShortID); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	requireContains(t, h.stdoutText(),
		"conversation 1 members, omitted:0, fallback:true, resync_required:false")
	if got := strings.Count(h.stdoutText(), "\n"); got != 2 {
		t.Fatalf("lines = %d, want the summary and one member", got)
	}
}

// TestConversationGroupsRepliesToAnUnlinkedRoot covers a root that carries only
// a message id: its cached replies still form one conversation.
func TestConversationGroupsRepliesToAnUnlinkedRoot(t *testing.T) {
	h := newHarness(t)
	root := h.seedThread(thread{serverID: "1", folder: "Inbox", subject: "планёрка",
		messageID: "<root@example.com>", day: 10})
	h.seedThread(thread{serverID: "2", folder: "Inbox", subject: "Re: планёрка",
		messageID: "<reply@example.com>", inReplyTo: "<root@example.com>", day: 11})

	if code := h.run("conversation", root.ShortID); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	requireContains(t, h.stdoutText(), "conversation 2 members, omitted:0, fallback:false")
}

// TestConversationGroupsCopiesOfOneMessage pins the anchor identity: the same
// message stored in two folders is one group, whichever copy is requested.
func TestConversationGroupsCopiesOfOneMessage(t *testing.T) {
	h := newHarness(t)
	inbox := h.seedThread(thread{serverID: "1", folder: "Inbox", subject: "отчёт",
		messageID: "<copy@example.com>", day: 10})
	sent := h.seedThread(thread{serverID: "1", folder: "Sent", subject: "отчёт",
		messageID: "<copy@example.com>", day: 10})
	if inbox.ShortID == sent.ShortID {
		t.Fatalf("one message in two folders shares the short id %s", inbox.ShortID)
	}

	answers := make([]string, 0, 2)
	for _, msg := range []cache.Message{inbox, sent} {
		if code := h.run("conversation", msg.ShortID); code != errs.CodeOK {
			t.Fatalf("code = %d for %s, stderr = %s", code, msg.ShortID, h.stderrText())
		}
		requireContains(t, h.stdoutText(), "conversation 2 members, omitted:0, fallback:false")
		answers = append(answers, h.stdoutText())
	}
	if answers[0] != answers[1] {
		t.Fatalf("copies answer differently:\n%s\n--- want ---\n%s", answers[1], answers[0])
	}
}

// TestConversationCopiesWithDifferentParentsAgree pins the canonical walk node:
// copies of one message reach one group even when only one copy carries a parent.
func TestConversationCopiesWithDifferentParentsAgree(t *testing.T) {
	h := newHarness(t)
	root := h.seedThread(thread{serverID: "1", folder: "Inbox", subject: "планёрка",
		messageID: "<root@example.com>", day: 9})
	inbox := h.seedThread(thread{serverID: "2", folder: "Inbox", subject: "Re: планёрка",
		messageID: "<copy@example.com>", day: 10})
	sent := h.seedThread(thread{serverID: "2", folder: "Sent", subject: "Re: планёрка",
		messageID: "<copy@example.com>", inReplyTo: "<root@example.com>", day: 10})
	useBackend(t, &untouchedBackend{t: t})

	want := "conversation 3 members, omitted:0, fallback:false"
	answers := make([]string, 0, 2)
	for _, msg := range []cache.Message{inbox, sent} {
		if code := h.run("conversation", msg.ShortID); code != errs.CodeOK {
			t.Fatalf("code = %d for %s, stderr = %s", code, msg.ShortID, h.stderrText())
		}
		requireContains(t, h.stdoutText(), want)
		requireContains(t, h.stdoutText(), root.ShortID)
		answers = append(answers, h.stdoutText())
	}
	if answers[0] != answers[1] {
		t.Fatalf("copies answer differently:\n%s\n--- want ---\n%s", answers[1], answers[0])
	}
}

// TestConversationLimitKeepsTheFallbackFlag pins fallback over the full match set:
// a limit that hides a copy must not turn two linked copies into a fallback.
func TestConversationLimitKeepsTheFallbackFlag(t *testing.T) {
	h := newHarness(t)
	inbox := h.seedThread(thread{serverID: "1", folder: "Inbox", subject: "отчёт",
		messageID: "<copy@example.com>", day: 10})
	h.seedThread(thread{serverID: "1", folder: "Sent", subject: "отчёт",
		messageID: "<copy@example.com>", day: 10})

	if code := h.run("conversation", inbox.ShortID, "--limit", "1"); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	requireContains(t, h.stdoutText(),
		"conversation 1 members, omitted:1, fallback:false, resync_required:false")
}

// TestConversationLongChainStaysOneGroup drops the fixed walk bound: a chain far
// longer than 16 hops is still one conversation from any member.
func TestConversationLongChainStaysOneGroup(t *testing.T) {
	h := newHarness(t)
	const length = 26
	members := make([]cache.Message, 0, length)
	for i := range length {
		item := thread{serverID: strconv.Itoa(i + 1), folder: "Inbox",
			subject: fmt.Sprintf("Re: thread %d", i), messageID: fmt.Sprintf("<m%d@example.com>", i),
			day: 1 + i}
		if i > 0 {
			item.inReplyTo = fmt.Sprintf("<m%d@example.com>", i-1)
		}
		members = append(members, h.seedThread(item))
	}

	want := fmt.Sprintf("conversation %d members, omitted:0, fallback:false", length)
	for _, index := range []int{0, length / 2, length - 1} {
		if code := h.run("conversation", members[index].ShortID, "--limit", "100"); code != errs.CodeOK {
			t.Fatalf("code = %d from member %d, stderr = %s", code, index, h.stderrText())
		}
		requireContains(t, h.stdoutText(), want)
	}
}

func TestConversationCycleDoesNotLoop(t *testing.T) {
	h := newHarness(t)
	first := h.seedThread(thread{serverID: "1", folder: "Inbox", subject: "loop",
		messageID: "<a@example.com>", inReplyTo: "<b@example.com>", day: 10})
	h.seedThread(thread{serverID: "2", folder: "Inbox", subject: "loop",
		messageID: "<b@example.com>", inReplyTo: "<a@example.com>", day: 11})

	if code := h.run("conversation", first.ShortID); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	requireContains(t, h.stdoutText(), "conversation 2 members, omitted:0")
}

func TestConversationCountsWhatTheLimitCut(t *testing.T) {
	h := newHarness(t)
	_, _, c := chain(h)

	if code := h.run("conversation", c.ShortID, "--limit", "1"); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	requireContains(t, h.stdoutText(), "conversation 1 members, omitted:2")
	if got := strings.Count(h.stdoutText(), "\n"); got != 2 {
		t.Fatalf("lines = %d, want the summary and one member", got)
	}

	if code := h.run("conversation", c.ShortID, "--limit", "500"); code != errs.CodeOK {
		t.Fatalf("a limit above the hard cap must clamp, code = %d", code)
	}
	requireContains(t, h.stdoutText(), "conversation 3 members, omitted:0")

	if code := h.run("conversation", c.ShortID, "--limit", "0"); code != errs.CodeOK {
		t.Fatalf("code = %d", code)
	}
	requireContains(t, h.stdoutText(), "conversation 3 members, omitted:0")
}

// TestConversationBudgetCutCountsOmitted keeps the summary honest: members the
// byte budget drops are omitted, not silently missing from the count.
func TestConversationBudgetCutCountsOmitted(t *testing.T) {
	h := newHarness(t)
	_, _, c := chain(h)

	if code := h.run("conversation", c.ShortID); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	whole := h.stdoutText()
	// A budget that fits the summary and two of the three member lines.
	lines := strings.Split(strings.TrimSuffix(whole, "\n"), "\n")
	budget := len(lines[0]) + 1 + len(lines[1]) + 1 + len(lines[2]) + 1
	t.Setenv("JMMMAIL_BUDGET", strconv.Itoa(budget))

	if code := h.run("conversation", c.ShortID); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	requireContains(t, h.stdoutText(), "conversation 2 members, omitted:1")
	if got := strings.Count(h.stdoutText(), "\n"); got != 3 {
		t.Fatalf("lines = %d, want the summary and two members:\n%s", got, h.stdoutText())
	}
	requireContains(t, h.stderrText(), "members cut (budget)")
}

// TestConversationBudgetFitsOnlyTheSummary pins the smallest budget: a remainder
// that fits no member line means zero members, not an unlimited answer.
func TestConversationBudgetFitsOnlyTheSummary(t *testing.T) {
	h := newHarness(t)
	_, _, c := chain(h)
	if code := h.run("conversation", c.ShortID); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	summary := len(strings.SplitN(h.stdoutText(), "\n", 2)[0])
	t.Setenv("JMMMAIL_BUDGET", strconv.Itoa(summary))

	if code := h.run("conversation", c.ShortID); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	if got := strings.Count(h.stdoutText(), "\n"); got != 1 {
		t.Fatalf("lines = %d, want the summary only:\n%s", got, h.stdoutText())
	}
	out := strings.TrimSuffix(h.stdoutText(), "\n")
	requireContains(t, out, "conversation 0 members, omitted:3")
	if len(out) > summary {
		t.Fatalf("answer is %d bytes, budget is %d: %q", len(out), summary, out)
	}
	requireContains(t, h.stderrText(), "members cut (budget)")
}

// TestConversationBudgetNeverExceedsTheLimit sweeps the cut points: the summary
// grows as members join omitted, and the answer still stays inside the budget.
func TestConversationBudgetNeverExceedsTheLimit(t *testing.T) {
	h := newHarness(t)
	const quantity = 12
	var last cache.Message
	for i := range quantity {
		item := thread{serverID: strconv.Itoa(i + 1), folder: "Inbox",
			subject: fmt.Sprintf("Re: budget %d", i), messageID: fmt.Sprintf("<b%d@example.com>", i),
			day: 1 + i}
		if i > 0 {
			item.inReplyTo = fmt.Sprintf("<b%d@example.com>", i-1)
		}
		last = h.seedThread(item)
	}
	args := []string{"conversation", last.ShortID, "--limit", "100"}
	if code := h.run(args...); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	lines := strings.Split(strings.TrimSuffix(h.stdoutText(), "\n"), "\n")
	if len(lines) != quantity+1 {
		t.Fatalf("lines = %d, want the summary and %d members:\n%s", len(lines), quantity, h.stdoutText())
	}

	check := func(budget int) {
		t.Helper()
		t.Setenv("JMMMAIL_BUDGET", strconv.Itoa(budget))
		if code := h.run(args...); code != errs.CodeOK {
			t.Fatalf("budget %d: code = %d, stderr = %s", budget, code, h.stderrText())
		}
		out := strings.TrimSuffix(h.stdoutText(), "\n")
		if len(out) > budget {
			t.Fatalf("budget %d: answer is %d bytes:\n%s", budget, len(out), out)
		}
		printed := strings.Split(out, "\n")
		var shown, omitted int
		if _, err := fmt.Sscanf(printed[0], "conversation %d members, omitted:%d", &shown, &omitted); err != nil {
			t.Fatalf("budget %d: summary %q: %v", budget, printed[0], err)
		}
		if len(printed)-1 != shown {
			t.Fatalf("budget %d: summary says %d members, printed %d:\n%s", budget, shown, len(printed)-1, out)
		}
		if shown+omitted != quantity {
			t.Fatalf("budget %d: %d shown + %d omitted, want %d:\n%s", budget, shown, omitted, quantity, out)
		}
	}

	budget := len(lines[0])
	check(budget)
	for _, line := range lines[1:] {
		budget += len(line) + 1
		check(budget)
		check(budget - 1)
	}
}

func TestConversationFormats(t *testing.T) {
	h := newHarness(t)
	_, _, c := chain(h)

	if code := h.run("conversation", c.ShortID, "-f", "json"); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	for _, want := range []string{
		`"members":3`, `"omitted":0`, `"fallback":false`, `"resync_required":false`,
		`"messages":[`, `"subject":"Re: invoice 2026-01"`, `"sender":"alice@example.com"`,
		`"folder":"Sent"`,
	} {
		requireContains(t, h.stdoutText(), want)
	}
	requireAbsent(t, h.stdoutText(), `"sync"`)

	if code := h.run("conversation", c.ShortID, "-f", "jsonl"); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	lines := strings.Split(strings.TrimSuffix(h.stdoutText(), "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("jsonl lines = %d:\n%s", len(lines), h.stdoutText())
	}
	requireContains(t, lines[0], `"members":3`)
	requireAbsent(t, lines[0], `"messages"`)
	requireContains(t, lines[3], c.ShortID)
}

func TestConversationReportsResyncRequired(t *testing.T) {
	h := newHarness(t)
	// An upgraded cache keeps the marker until a sync fills the new columns; the
	// member below still carries no relationship identity.
	if err := h.cache.WithWrite(t.Context(), time.Second, func(w *cache.Writer) error {
		return w.SetMeta(cache.MetaUpgraded, "2->3")
	}); err != nil {
		t.Fatalf("mark the upgrade: %v", err)
	}
	lonely := h.seedThread(thread{serverID: "1", folder: "Inbox", subject: "старое", day: 10})

	if code := h.run("conversation", lonely.ShortID); code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	requireContains(t, h.stdoutText(), "fallback:true, resync_required:true")

	linked := h.seedThread(thread{serverID: "2", folder: "Inbox", subject: "новое",
		conversationID: "AAQkAGU2", day: 11})
	if code := h.run("conversation", linked.ShortID); code != errs.CodeOK {
		t.Fatalf("code = %d", code)
	}
	requireContains(t, h.stdoutText(), "resync_required:false")
}

func TestConversationIsReadOnlyAndOffline(t *testing.T) {
	h := newHarness(t)
	_, _, c := chain(h)
	backend := &untouchedBackend{t: t}
	useBackend(t, backend)

	beforeBytes, beforeNames := snapshotCache(t, h.cache.Path)
	for _, args := range [][]string{
		{"conversation", c.ShortID},
		{"conversation", c.ShortID, "-f", "json"},
		{"conversation", c.ShortID, "-f", "jsonl"},
	} {
		if code := h.run(args...); code != errs.CodeOK {
			t.Fatalf("%v code = %d, stderr = %s", args, code, h.stderrText())
		}
	}
	afterBytes, afterNames := snapshotCache(t, h.cache.Path)
	if !bytes.Equal(beforeBytes, afterBytes) {
		t.Fatal("conversation changed the cache file")
	}
	if beforeNames != afterNames {
		t.Fatalf("cache files = %q, want %q", afterNames, beforeNames)
	}
	if backend.used != "" {
		t.Fatalf("conversation called %s", backend.used)
	}
}

func TestConversationRejectsUnknownIDs(t *testing.T) {
	h := newHarness(t)
	chain(h)

	if code := h.run("conversation", "zzzzzzz"); code != errs.CodeNotFound {
		t.Fatalf("code = %d, stderr = %s", code, h.stderrText())
	}
	if code := h.run("conversation", "  "); code != errs.CodeConfig {
		t.Fatalf("empty id code = %d", code)
	}
	if code := h.run("conversation", "-a", "personal", "abc1234"); code != errs.CodeNotFound {
		t.Fatalf("no cache code = %d, stderr = %s", code, h.stderrText())
	}
	requireContains(t, h.stderrText(), "cache not synced")
}

// TestConversationRegistered pins the command tree an agent sees.
func TestConversationRegistered(t *testing.T) {
	root := newRoot(nil)
	found, _, err := root.Find([]string{"conversation"})
	if err != nil || found.Name() != "conversation" {
		t.Fatalf("conversation not registered: %v", err)
	}
}
