package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// commentFixture is one footer comment: the page container is its only ancestor.
func commentFixture(id, body string) string {
	return fmt.Sprintf(`{"id":%q,"container":{"id":"1","type":"page"},`+
		`"ancestors":[{"id":"1","type":"page"}],`+
		`"history":{"createdBy":{"displayName":"Alice"},"createdDate":"2026-11-30T10:00:00Z"},`+
		`"version":{"number":1,"by":{"displayName":"Alice"}},`+
		`"body":{"storage":{"value":%q}},"extensions":{"location":""},`+
		`"_links":{"base":"https://wiki.example.com","webui":"/pages/%s"}}`, id, body, id)
}

// inlineCommentFixture is one inline comment anchored on "Run it"; status "" means unresolved.
func inlineCommentFixture(id, body, status string) string {
	return fmt.Sprintf(`{"id":%q,"container":{"id":"1","type":"page"},`+
		`"ancestors":[{"id":"1","type":"page"}],`+
		`"history":{"createdBy":{"displayName":"Bob"},"createdDate":"2026-11-30T11:00:00Z"},`+
		`"body":{"storage":{"value":%q}},`+
		`"extensions":{"location":"inline","resolution":{"status":%q},`+
		`"inlineProperties":{"originalSelection":"Run it","matchCount":1,"matchIndex":0}},`+
		`"_links":{"base":"https://wiki.example.com","webui":"/pages/%s"}}`, id, body, status, id)
}

// commentsServer serves page 1 with one footer and one resolved inline comment.
func commentsServer(t *testing.T) {
	t.Helper()
	comments := listFixture([]string{
		commentFixture("100", "<p>First.</p>"),
		inlineCommentFixture("101", "<p>Inline.</p>", "resolved"),
	}, 0, "")
	newCanned(t, fixture(map[string]string{
		"/content/1":               pageFixture("1", "Runbook", storageBody),
		"/content/1/child/comment": comments,
	}))
}

// pagedCommentsServer answers two comment pages, linked by _links.next.
func pagedCommentsServer(t *testing.T) *canned {
	t.Helper()
	first := listFixture([]string{commentFixture("100", "<p>First.</p>")}, 0,
		"/rest/api/content/1/child/comment?start=1&limit=25")
	second := listFixture([]string{commentFixture("101", "<p>Second.</p>")}, 1, "")
	return newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/rest/api/content/1":
			writeJSON(w, pageFixture("1", "Runbook", storageBody))
		case r.URL.Path == "/rest/api/content/1/child/comment" && r.URL.Query().Get("start") == "1":
			writeJSON(w, second)
		case r.URL.Path == "/rest/api/content/1/child/comment":
			writeJSON(w, first)
		default:
			failJSON(w, http.StatusNotFound, "no such page")
		}
	})
}

// TestCommentList covers FR-021: one line per comment with author, time, flags and body.
func TestCommentList(t *testing.T) {
	commentsServer(t)
	code, stdout, stderr := run(t, "comment", "list", "1")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout,
		"id=100 author=Alice at=2026-11-30T10:00:00Z inline=false resolved=false First.",
		"id=101 author=Bob at=2026-11-30T11:00:00Z inline=true resolved=true Inline.")
	wantMissing(t, "stdout", stdout, "<p>First.</p>")
}

// TestCommentListInline covers --inline: footer comments are filtered out client-side.
func TestCommentListInline(t *testing.T) {
	commentsServer(t)
	code, stdout, stderr := run(t, "comment", "list", "1", "--inline")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "id=101", "inline=true")
	wantMissing(t, "stdout", stdout, "id=100")
}

// TestCommentListEmpty covers the documented empty answer: "no comments", exit 0.
func TestCommentListEmpty(t *testing.T) {
	newCanned(t, fixture(map[string]string{
		"/content/1":               pageFixture("1", "Runbook", storageBody),
		"/content/1/child/comment": listFixture(nil, 0, ""),
	}))
	code, stdout, stderr := run(t, "comment", "list", "1")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "no comments")
}

// TestCommentListStorage covers --body-format: storage keeps the raw XHTML body.
func TestCommentListStorage(t *testing.T) {
	commentsServer(t)
	code, stdout, stderr := run(t, "comment", "list", "1", "--body-format", "storage")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "<p>First.</p>")
}

// TestCommentListAll covers D8: --all follows the next link instead of stopping at one page.
func TestCommentListAll(t *testing.T) {
	c := pagedCommentsServer(t)
	code, stdout, stderr := run(t, "comment", "list", "1", "--all")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "id=100", "id=101")
	if got := len(c.requests()); got != 3 {
		t.Fatalf("requests = %d, want 3 (page, start=0, start=1): %v", got, c.requests())
	}
}

// TestCommentListJSON covers the JSON shape: the model, one array for every format.
func TestCommentListJSON(t *testing.T) {
	for _, format := range []string{"json", "jsonl"} {
		t.Run(format, func(t *testing.T) {
			commentsServer(t)
			code, stdout, stderr := run(t, "comment", "list", "1", "--format", format)
			if code != int(errs.OK) {
				t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
			}
			var got []map[string]any
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatalf("stdout = %q, not a JSON array: %v", stdout, err)
			}
			if len(got) != 2 {
				t.Fatalf("comments = %v, want 2", got)
			}
			wantCommentFields(t, got[0])
		})
	}
}

// wantCommentFields asserts the documented fields of the first listed comment.
func wantCommentFields(t *testing.T, got map[string]any) {
	t.Helper()
	for field, want := range map[string]any{
		"id": "100", "author": "Alice", "created": "2026-11-30T10:00:00Z",
		"body": "First.", "url": "https://wiki.example.com/pages/100",
	} {
		if got[field] != want {
			t.Fatalf("%s = %v, want %v (%v)", field, got[field], want, got)
		}
	}
}

// TestCommentListRejectsBadReference covers the shared reference rule: junk exits 2, no request.
func TestCommentListRejectsBadReference(t *testing.T) {
	c := newCanned(t, fixture(nil))
	code, stdout, stderr := run(t, "comment", "list", "nonsense")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty on a failure", stdout)
	}
	if got := c.requests(); len(got) != 0 {
		t.Fatalf("requests = %v, want none", got)
	}
}

// sentComment is the decoded body of one comment POST.
type sentComment struct {
	Type      string `json:"type"`
	Container struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	} `json:"container"`
	Ancestors []struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	} `json:"ancestors"`
	Body struct {
		Storage struct {
			Value          string `json:"value"`
			Representation string `json:"representation"`
		} `json:"storage"`
	} `json:"body"`
	Extensions struct {
		Location         string `json:"location"`
		InlineProperties struct {
			OriginalSelection string `json:"originalSelection"`
			MatchCount        int    `json:"matchCount"`
			MatchIndex        int    `json:"matchIndex"`
		} `json:"inlineProperties"`
	} `json:"extensions"`
}

// commentAddServer serves page 1 with the given storage body and answers every comment POST.
func commentAddServer(t *testing.T, pageBody string) *canned {
	t.Helper()
	return newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/rest/api/content/1" && r.Method == http.MethodGet:
			writeJSON(w, pageFixture("1", "Runbook", pageBody))
		case r.URL.Path == "/rest/api/content" && r.Method == http.MethodPost:
			writeJSON(w, commentFixture("200", "<p>Posted.</p>"))
		default:
			failJSON(w, http.StatusNotFound, "no such page")
		}
	})
}

// sentCommentOf returns the single comment POST, asserting the path it went to.
func sentCommentOf(t *testing.T, c *canned) sentComment {
	t.Helper()
	got := oneWrite(t, c, http.MethodPost)
	if got.path != "/content" {
		t.Fatalf("POST path = %q, want /content", got.path)
	}
	return decodeComment(t, got)
}

// decodeComment decodes one recorded comment POST.
func decodeComment(t *testing.T, got hit) sentComment {
	t.Helper()
	var decoded sentComment
	if err := json.Unmarshal(got.body, &decoded); err != nil {
		t.Fatalf("%s %s body = %q, not JSON: %v", got.method, got.path, got.body, err)
	}
	return decoded
}

// TestCommentAddFooter covers FR-023: a plain body becomes a footer comment on the page.
func TestCommentAddFooter(t *testing.T) {
	c := commentAddServer(t, storageBody)
	code, stdout, stderr := run(t, "comment", "add", "1", "--body", "Hello there")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "id=200", "url=https://wiki.example.com/pages/200")
	sent := sentCommentOf(t, c)
	if sent.Type != "comment" || sent.Container.ID != "1" || sent.Container.Type != "page" {
		t.Fatalf("sent = %+v, want a comment on page 1", sent)
	}
	if len(sent.Ancestors) != 0 {
		t.Fatalf("ancestors = %v, want none without --reply-to", sent.Ancestors)
	}
	wantContains(t, "body", sent.Body.Storage.Value, "Hello there")
	if sent.Body.Storage.Representation != "storage" {
		t.Fatalf("representation = %q, want storage", sent.Body.Storage.Representation)
	}
	if sent.Extensions.Location != "" {
		t.Fatalf("extensions = %+v, want none on a footer comment", sent.Extensions)
	}
}

// TestCommentAddReply covers FR-024: a reply carries the comment ancestor and nothing else.
func TestCommentAddReply(t *testing.T) {
	for name, parent := range map[string]string{
		"footer": commentFixture("100", "<p>First.</p>"),
		"inline": inlineCommentFixture("100", "<p>Inline.</p>", ""),
	} {
		t.Run(name, func(t *testing.T) {
			c := replyServer(t, parent)
			code, _, stderr := run(t, "comment", "add", "1", "--body", "Answer", "--reply-to", "100")
			if code != int(errs.OK) {
				t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
			}
			wantReply(t, sentCommentOf(t, c))
		})
	}
}

// replyServer answers page 1 with the parent comment on it, plus the reply POST.
func replyServer(t *testing.T, parent string) *canned {
	t.Helper()
	return newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			writeJSON(w, commentFixture("201", "<p>Answer.</p>"))
		case r.URL.Path == "/rest/api/content/1":
			writeJSON(w, pageFixture("1", "Runbook", storageBody))
		case r.URL.Path == "/rest/api/content/1/child/comment":
			writeJSON(w, listFixture([]string{parent}, 0, ""))
		default:
			failJSON(w, http.StatusNotFound, "no such page")
		}
	})
}

// wantReply asserts the one shape a reply may send: the ancestor, no container, no location.
func wantReply(t *testing.T, sent sentComment) {
	t.Helper()
	if len(sent.Ancestors) != 1 || sent.Ancestors[0].ID != "100" || sent.Ancestors[0].Type != "comment" {
		t.Fatalf("ancestors = %v, want [{100 comment}]", sent.Ancestors)
	}
	if sent.Container.ID != "" {
		t.Fatalf("container = %v, want none on a reply", sent.Container)
	}
	if sent.Extensions.Location != "" {
		t.Fatalf("extensions = %+v, want no location on a reply", sent.Extensions)
	}
}

// TestCommentAddInline covers D20: the occurrence count is derived from the page, never supplied.
func TestCommentAddInline(t *testing.T) {
	c := commentAddServer(t, storageBody)
	code, _, stderr := run(t, "comment", "add", "1", "--body", "Off by one",
		"--inline", "--text", "Run it")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	sent := sentCommentOf(t, c)
	anchor := sent.Extensions
	if anchor.Location != "inline" {
		t.Fatalf("location = %q, want inline", anchor.Location)
	}
	if anchor.InlineProperties.OriginalSelection != "Run it" {
		t.Fatalf("originalSelection = %q, want %q", anchor.InlineProperties.OriginalSelection, "Run it")
	}
	if anchor.InlineProperties.MatchCount != 1 || anchor.InlineProperties.MatchIndex != 0 {
		t.Fatalf("inlineProperties = %+v, want matchCount 1 and matchIndex 0", anchor.InlineProperties)
	}
}

// TestCommentAddInlineMatchIndex covers --match-index: it selects the occurrence, the count stays
// the derived total.
func TestCommentAddInlineMatchIndex(t *testing.T) {
	c := commentAddServer(t, "<p>Run it. Run it.</p>")
	code, _, stderr := run(t, "comment", "add", "1", "--body", "Second",
		"--inline", "--text", "Run it", "--match-index", "1")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	props := sentCommentOf(t, c).Extensions.InlineProperties
	if props.MatchCount != 2 || props.MatchIndex != 1 {
		t.Fatalf("inlineProperties = %+v, want matchCount 2 and matchIndex 1", props)
	}
}

// TestCommentAddInlineMissingText covers D20: text the page does not hold exits 2, no POST.
func TestCommentAddInlineMissingText(t *testing.T) {
	c := commentAddServer(t, storageBody)
	code, stdout, stderr := run(t, "comment", "add", "1", "--body", "Off by one",
		"--inline", "--text", "not on this page")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty on a failure", stdout)
	}
	wantContains(t, "stderr", stderr, "not on this page")
	if got := writes(c, http.MethodPost); len(got) != 0 {
		t.Fatalf("POST requests = %v, want none", got)
	}
}

// TestCommentAddUsage covers the flag rules of data-model validation 6.
func TestCommentAddUsage(t *testing.T) {
	cases := map[string][]string{
		"empty body":           {"comment", "add", "1", "--body", "   "},
		"no body":              {"comment", "add", "1"},
		"inline no text":       {"comment", "add", "1", "--body", "hi", "--inline"},
		"inline and reply":     {"comment", "add", "1", "--body", "hi", "--inline", "--text", "Run it", "--reply-to", "100"},
		"match-count flag":     {"comment", "add", "1", "--body", "hi", "--inline", "--text", "Run it", "--match-count", "2"},
		"body and file":        {"comment", "add", "1", "--body", "hi", "--body-file", "x.md"},
		"negative index":       {"comment", "add", "1", "--body", "hi", "--inline", "--text", "Run it", "--match-index", "-1"},
		"two body positionals": {"comment", "add", "1", "--body", "hi", "extra"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			c := commentAddServer(t, storageBody)
			code, stdout, stderr := run(t, args...)
			if code != int(errs.Usage) {
				t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
			}
			if stdout != "" {
				t.Fatalf("stdout = %q, want empty on a failure", stdout)
			}
			if got := c.requests(); len(got) != 0 {
				t.Fatalf("requests = %v, want none", got)
			}
		})
	}
}

// TestCommentAddDryRun covers D9: the POST is printed, nothing is sent.
func TestCommentAddDryRun(t *testing.T) {
	c := commentAddServer(t, storageBody)
	code, stdout, stderr := run(t, "comment", "add", "1", "--body", "Hello", "--dry-run")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "POST /rest/api/content", `"type":"comment"`, "Hello")
	if got := writes(c, http.MethodPost); len(got) != 0 {
		t.Fatalf("POST requests = %v, want none", got)
	}
}

// TestCommentAddBodyFromStdin covers the trailing "-" form of the body source.
func TestCommentAddBodyFromStdin(t *testing.T) {
	stdinFrom(t, "From stdin")
	c := commentAddServer(t, storageBody)
	code, _, stderr := run(t, "comment", "add", "1", "-")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	sent := sentCommentOf(t, c)
	wantContains(t, "body", sent.Body.Storage.Value, "From stdin")
}

// TestCommentAddJSON covers the JSON shape of a posted comment.
func TestCommentAddJSON(t *testing.T) {
	commentAddServer(t, storageBody)
	code, stdout, stderr := run(t, "comment", "add", "1", "--body", "Hello", "--format", "json")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout = %q, not one JSON object: %v", stdout, err)
	}
	if got["id"] != "200" || got["url"] == "" {
		t.Fatalf("json = %v, want the new id and url", got)
	}
}

// stdinFrom makes os.Stdin read text for the rest of the test.
func stdinFrom(t *testing.T, text string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatalf("write stdin fixture: %v", err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open stdin fixture: %v", err)
	}
	previous := os.Stdin
	os.Stdin = file
	t.Cleanup(func() {
		os.Stdin = previous
		_ = file.Close()
	})
}

// TestCommentAddReplyWrongPage covers the reference the caller typed: a parent the page does not
// own is a usage error, and nothing is posted.
func TestCommentAddReplyWrongPage(t *testing.T) {
	c := newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/content/1":
			writeJSON(w, pageFixture("1", "Runbook", storageBody))
		case "/rest/api/content/1/child/comment":
			writeJSON(w, listFixture([]string{commentFixture("101", "<p>Other.</p>")}, 0, ""))
		default:
			failJSON(w, http.StatusNotFound, "no such page")
		}
	})
	code, stdout, stderr := run(t, "comment", "add", "1", "--body", "Answer", "--reply-to", "100")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty on a failure", stdout)
	}
	wantContains(t, "stderr", stderr, "comment 100 is not on page 1")
	if got := writes(c, http.MethodPost); len(got) != 0 {
		t.Fatalf("POST requests = %v, want none", got)
	}
}

// TestCommentAddReplyWithoutRef covers the form that names only the parent: the parent decides.
func TestCommentAddReplyWithoutRef(t *testing.T) {
	c := newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			failJSON(w, http.StatusNotFound, "a reply must not read a page")
			return
		}
		writeJSON(w, commentFixture("201", "<p>Answer.</p>"))
	})
	code, _, stderr := run(t, "comment", "add", "--body", "Answer", "--reply-to", "100")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantReply(t, sentCommentOf(t, c))
}
