package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/content/md"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// storageBody is one small storage body: the converter turns it into a Markdown heading.
const storageBody = `<h1>Deploy</h1><p>Run it.</p>`

// pageServer serves one page both by id and by title lookup.
func pageServer(t *testing.T) {
	t.Helper()
	page := pageFixture("1", "Runbook", storageBody)
	newCanned(t, fixture(map[string]string{
		"/content/1": page,
		"/content":   listFixture([]string{page}, 0, ""),
	}))
}

// TestPageGetReferenceForms covers FR-005: all three forms resolve to the same page.
func TestPageGetReferenceForms(t *testing.T) {
	forms := map[string][]string{
		"id":       {"page", "get", "1"},
		"url":      {"page", "get", "/wiki/spaces/DEV/pages/1/Runbook"},
		"viewpage": {"page", "get", "/pages/viewpage.action?pageId=1"},
		"title":    {"page", "get", "--space", "DEV", "--title", "Runbook"},
	}
	var first string
	for name, args := range forms {
		t.Run(name, func(t *testing.T) {
			pageServer(t)
			code, stdout, stderr := run(t, args...)
			if code != int(errs.OK) {
				t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
			}
			wantContains(t, "stdout", stdout,
				`id=1 space=DEV version=7 updated=2026-11-30T13:00:00Z parent=9 title="Runbook"`,
				"url=https://wiki.example.com/spaces/DEV/pages/1/Runbook",
				"Deploy", "Run it.")
			wantMissing(t, "stdout", stdout, "<h1>")
			stdout = strings.ReplaceAll(stdout, os.Getenv("XDG_CONFIG_HOME"), "$XDG_CONFIG_HOME")
			if first != "" && stdout != first {
				t.Fatalf("form %s differs:\n%s\nwant\n%s", name, stdout, first)
			}
			first = stdout
		})
	}
}

// TestPageGetBodyFormats covers FR-007: Markdown by default, raw storage on request.
func TestPageGetBodyFormats(t *testing.T) {
	t.Run("markdown", func(t *testing.T) {
		pageServer(t)
		code, stdout, stderr := run(t, "page", "get", "1")
		if code != int(errs.OK) {
			t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
		}
		wantContains(t, "stdout", stdout, "# Deploy")
		wantMissing(t, "stdout", stdout, "<h1>")
	})
	t.Run("storage", func(t *testing.T) {
		pageServer(t)
		code, stdout, stderr := run(t, "page", "get", "1", "--body-format", "storage")
		if code != int(errs.OK) {
			t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
		}
		if !strings.HasSuffix(stdout, storageBody+"\n") {
			t.Fatalf("stdout = %q, want the raw storage body %q", stdout, storageBody)
		}
	})
}

// TestPageGetJSON covers the JSON contract fields, for both structured formats.
func TestPageGetJSON(t *testing.T) {
	for _, format := range []string{"json", "jsonl"} {
		t.Run(format, func(t *testing.T) {
			pageServer(t)
			code, stdout, stderr := run(t, "page", "get", "1", "--format", format)
			if code != int(errs.OK) {
				t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
			}
			var got map[string]any
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatalf("stdout = %q, not one JSON object: %v", stdout, err)
			}
			wantPageFields(t, got)
		})
	}
}

// wantPageFields asserts the documented fields of one page read.
func wantPageFields(t *testing.T, got map[string]any) {
	t.Helper()
	for field, want := range map[string]any{
		"id": "1", "title": "Runbook", "space": "DEV", "version": float64(7),
		"updated": "2026-11-30T13:00:00Z", "parent": "9",
		"url": "https://wiki.example.com/spaces/DEV/pages/1/Runbook",
	} {
		if got[field] != want {
			t.Fatalf("%s = %v, want %v", field, got[field], want)
		}
	}
	wantContains(t, "body", fmt.Sprint(got["body"]), "Deploy")
	if labels, ok := got["labels"].([]any); !ok || len(labels) != 1 || labels[0] != "ops" {
		t.Fatalf("labels = %v, want [ops]", got["labels"])
	}
}

// TestPageGetWritesFile covers FR-008: the body goes to the file, metadata stays on stdout.
func TestPageGetWritesFile(t *testing.T) {
	pageServer(t)
	path := filepath.Join(t.TempDir(), "page.md")
	code, stdout, stderr := run(t, "page", "get", "1", "-o", path)
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "id=1", `title="Runbook"`)
	wantMissing(t, "stdout", stdout, "Deploy", "Run it.")
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	wantContains(t, "file", string(saved), "# Deploy", "Run it.")
	wantMissing(t, "file", string(saved), "<h1>")
	wantContains(t, "stderr", stderr, fmt.Sprintf("wrote %d bytes to %s", len(saved), path))
}

// TestPageGetMaxBytesCapsStdoutOnly covers rule 7: --max-bytes never cuts a saved body.
func TestPageGetMaxBytesCapsStdoutOnly(t *testing.T) {
	pageServer(t)
	path := filepath.Join(t.TempDir(), "page.md")
	code, stdout, stderr := run(t, "page", "get", "1", "-o", path, "--max-bytes", "80")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	kept := keptFromNote(t, stdout)
	wantContains(t, "stderr", stderr, fmt.Sprintf("truncated: kept %d bytes", kept))
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	wantContains(t, "file", string(saved), "Deploy", "Run it.")
}

// keptFromNote reads the count the note claims, so stdout and stderr must agree
// with what was actually written (FR-017).
func keptFromNote(t *testing.T, stdout string) int {
	t.Helper()
	_, rest, ok := strings.Cut(stdout, "[truncated: kept ")
	if !ok {
		t.Fatalf("stdout carries no truncation note: %q", stdout)
	}
	kept, _, ok := strings.Cut(rest, " ")
	if !ok {
		t.Fatalf("note does not state a count: %q", stdout)
	}
	n, err := strconv.Atoi(kept)
	if err != nil {
		t.Fatalf("note count %q: %v", kept, err)
	}
	if body, _, _ := strings.Cut(stdout, "\n[truncated:"); len(body) != n {
		t.Fatalf("note claims %d kept bytes, stdout carries %d", n, len(body))
	}
	return n
}

// TestPageGetNotesDroppedElements covers rule 6: a macro with no Markdown form is reported.
func TestPageGetNotesDroppedElements(t *testing.T) {
	body := `<p>hi</p><ac:structured-macro ac:name="toc"/><ri:page ri:content-title="Other"/>`
	newCanned(t, fixture(map[string]string{"/content/1": pageFixture("1", "Runbook", body)}))
	code, stdout, stderr := run(t, "page", "get", "1")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "hi")
	wantContains(t, "stderr", stderr, "conversion dropped: ac:structured-macro, ri:page")
}

// TestPageGetUsageErrors covers the reference, format and flag usage failures.
func TestPageGetUsageErrors(t *testing.T) {
	cases := map[string][]string{
		"space without title":  {"page", "get", "--space", "DEV"},
		"title without space":  {"page", "get", "--title", "Runbook"},
		"ref and title pair":   {"page", "get", "1", "--space", "DEV", "--title", "Runbook"},
		"no reference":         {"page", "get"},
		"unknown body format":  {"page", "get", "1", "--body-format", "html"},
		"two positional pages": {"page", "get", "1", "2"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			pageServer(t)
			code, stdout, stderr := run(t, args...)
			if code != int(errs.Usage) {
				t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
			}
			if stdout != "" {
				t.Fatalf("stdout = %q, want empty on a failure", stdout)
			}
		})
	}
}

// TestPageChildrenAllFollowsPagination covers FR-012: --all walks the next links.
func TestPageChildrenAllFollowsPagination(t *testing.T) {
	page := pageFixture("1", "Runbook", storageBody)
	c := newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/content/1":
			writeJSON(w, page)
		case "/rest/api/content/1/child/page":
			start := r.URL.Query().Get("start")
			if start == "0" {
				next := "/rest/api/content/1/child/page?start=1&limit=25"
				writeJSON(w, listFixture([]string{rowFixture("2", "Child A")}, 0, next))
				return
			}
			writeJSON(w, listFixture([]string{rowFixture("3", "Child B")}, 1, ""))
		default:
			failJSON(w, http.StatusNotFound, "no such page")
		}
	})
	code, stdout, stderr := run(t, "page", "children", "1", "--all")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout,
		`id=2 parent=1 depth=1 version=3 title="Child A"`,
		`id=3 parent=1 depth=1 version=3 title="Child B"`)
	wantMissing(t, "stderr", stderr, "more results exist")
	if got := len(c.requests()); got != 3 {
		t.Fatalf("requests = %d, want 3 (page, start=0, start=1): %v", got, c.requests())
	}
	if start := c.requests()[2].query.Get("start"); start != "1" {
		t.Fatalf("second listing start = %q, want 1", start)
	}
}

// TestPageChildrenLimitReachesRequest covers the --limit default and override.
func TestPageChildrenLimitReachesRequest(t *testing.T) {
	page := pageFixture("1", "Runbook", storageBody)
	c := newCanned(t, fixture(map[string]string{
		"/content/1":            page,
		"/content/1/child/page": listFixture([]string{rowFixture("2", "Child", "1")}, 0, ""),
	}))
	if code, _, stderr := run(t, "page", "children", "1"); code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if code, _, stderr := run(t, "page", "children", "1", "--limit", "5"); code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	got := c.requests()
	if len(got) != 4 {
		t.Fatalf("requests = %v, want four", got)
	}
	if limit := got[1].query.Get("limit"); limit != "25" {
		t.Fatalf("default limit = %q, want 25", limit)
	}
	if limit := got[3].query.Get("limit"); limit != "5" {
		t.Fatalf("--limit = %q, want 5", limit)
	}
}

// TestPageChildrenCapNote covers rule 5: the cap is reported and the exit stays 0.
func TestPageChildrenCapNote(t *testing.T) {
	page := pageFixture("1", "Runbook", storageBody)
	c := newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/api/content/1" {
			writeJSON(w, page)
			return
		}
		start, err := strconv.Atoi(r.URL.Query().Get("start"))
		if err != nil {
			failJSON(w, http.StatusBadRequest, "bad start")
			return
		}
		rows := make([]string, 25)
		for i := range rows {
			rows[i] = rowFixture(strconv.Itoa(start+i), "Child")
		}
		next := fmt.Sprintf("/rest/api/content/1/child/page?start=%d&limit=25", start+len(rows))
		writeJSON(w, listFixture(rows, start, next))
	})
	code, stdout, stderr := run(t, "page", "children", "1", "--all", "--max-bytes", "0")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stderr", stderr, "more results exist: rerun with --limit")
	lines := strings.Count(strings.TrimSuffix(stdout, "\n"), "\n") + 1
	if lines != 1000 {
		t.Fatalf("lines = %d, want the 1000-item cap (%d requests)", lines, len(c.requests()))
	}
}

// TestPageChildrenContent covers --content: the child body joins the listing line.
func TestPageChildrenContent(t *testing.T) {
	page := pageFixture("1", "Runbook", storageBody)
	child := pageFixture("2", "Child A", "<p>child body</p>")
	newCanned(t, fixture(map[string]string{
		"/content/1":            page,
		"/content/2":            child,
		"/content/1/child/page": listFixture([]string{rowFixture("2", "Child A", "1")}, 0, ""),
	}))
	code, stdout, stderr := run(t, "page", "children", "1", "--content")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, `id=2 parent=1 depth=1 version=3 title="Child A"`, "child body")
}

// TestPageTree covers the space listing shape: one line per page with its depth.
func TestPageTree(t *testing.T) {
	newCanned(t, fixture(map[string]string{
		"/space/DEV/content": listFixture([]string{
			rowFixture("1", "Root"),
			rowFixture("2", "Child", "1"),
		}, 0, ""),
	}))
	code, stdout, stderr := run(t, "page", "tree", "--space", "DEV")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout,
		`id=1 parent= depth=0 version=3 title="Root"`,
		`id=2 parent=1 depth=1 version=3 title="Child"`)
}

// TestPageTreeRequiresSpace covers the missing --space usage error.
func TestPageTreeRequiresSpace(t *testing.T) {
	newCanned(t, fixture(nil))
	code, _, stderr := run(t, "page", "tree")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	wantContains(t, "stderr", stderr, "--space")
}

// TestPageHistory covers FR-010: one version's metadata and body, current version alongside.
func TestPageHistory(t *testing.T) {
	page := pageFixture("1", "Runbook", storageBody)
	version := `{"number":3,"when":"2026-11-29T10:00:00Z","content":{"id":"1","title":"Runbook",` +
		`"body":{"storage":{"value":"<p>Old run.</p>"}}},` +
		`"_links":{"base":"https://wiki.example.com","webui":"/spaces/DEV/pages/1/Runbook"}}`
	newCanned(t, fixture(map[string]string{
		"/content/1":           page,
		"/content/1/version/3": version,
	}))
	code, stdout, stderr := run(t, "page", "history", "1", "--version", "3")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "version=3", `title="Runbook"`, "current=7", "Old run.")
	wantMissing(t, "stdout", stdout, "Deploy")

	code, stdout, stderr = run(t, "page", "history", "1", "--format", "json")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout = %q, not one JSON object: %v", stdout, err)
	}
	if got["version"] != float64(7) {
		t.Fatalf("version = %v, want the current 7", got["version"])
	}
}

// TestPageDiff covers FR-010: the unified diff carries both version headers.
func TestPageDiff(t *testing.T) {
	page := pageFixture("1", "Runbook", storageBody)
	version := func(number int, body string) string {
		return fmt.Sprintf(`{"number":%d,"when":"2026-11-29T10:00:00Z","content":{"id":"1",`+
			`"title":"Runbook","body":{"storage":{"value":%q}}},`+
			`"_links":{"base":"https://wiki.example.com","webui":"/spaces/DEV/pages/1/Runbook"}}`,
			number, body)
	}
	newCanned(t, fixture(map[string]string{
		"/content/1":           page,
		"/content/1/version/1": version(1, "<p>one</p>"),
		"/content/1/version/2": version(2, "<p>two</p>"),
	}))
	code, stdout, stderr := run(t, "page", "diff", "1", "--from", "1", "--to", "2")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "--- a/version/1", "+++ b/version/2", "-<p>one</p>", "+<p>two</p>")
}

// TestPageDiffRequiresVersions covers the missing --from/--to usage error.
func TestPageDiffRequiresVersions(t *testing.T) {
	pageServer(t)
	code, _, stderr := run(t, "page", "diff", "1", "--from", "1")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	wantContains(t, "stderr", stderr, "--from")
}

// restrictionsFixture is one byOperation answer: read by user, update by group.
const restrictionsFixture = `{"results":[` +
	`{"operation":"read","restrictions":{"user":{"results":[{"name":"alice"}]},` +
	`"group":{"results":[{"name":"dev"}]}}},` +
	`{"operation":"update","restrictions":{"user":{"results":[]},"group":{"results":[]}}}]}`

// TestPageRestrictionsGet covers FR-019: both operations, "none" for an empty list.
func TestPageRestrictionsGet(t *testing.T) {
	page := pageFixture("1", "Runbook", storageBody)
	newCanned(t, fixture(map[string]string{
		"/content/1":                         page,
		"/content/1/restriction/byOperation": restrictionsFixture,
	}))
	code, stdout, stderr := run(t, "page", "restrictions", "get", "1")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "read users=alice groups=dev", "update users=none groups=none")

	code, stdout, stderr = run(t, "page", "restrictions", "get", "1", "--format", "json")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	var got struct {
		Read   struct{ Users, Groups []string }
		Update struct{ Users, Groups []string }
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout = %q, not one JSON object: %v", stdout, err)
	}
	if len(got.Read.Users) != 1 || got.Read.Users[0] != "alice" || got.Read.Groups[0] != "dev" {
		t.Fatalf("read = %+v, want alice/dev", got.Read)
	}
	if got.Update.Users == nil || len(got.Update.Users) != 0 {
		t.Fatalf("update users = %v, want [] rather than null", got.Update.Users)
	}
}

// sentRequest is the decoded JSON body of one write request.
type sentRequest struct {
	Type      string                `json:"type"`
	Title     string                `json:"title"`
	Space     struct{ Key string }  `json:"space"`
	Ancestors []struct{ ID string } `json:"ancestors"`
	Version   struct {
		Number    int    `json:"number"`
		MinorEdit bool   `json:"minorEdit"`
		Message   string `json:"message"`
	} `json:"version"`
	Body struct {
		Storage struct {
			Value          string `json:"value"`
			Representation string `json:"representation"`
		} `json:"storage"`
	} `json:"body"`
}

// answerPage is one page answer at a chosen version; a write reports what the server stored.
func answerPage(id, title, body string, version int) string {
	return fmt.Sprintf(`{"id":%q,"title":%q,"space":{"key":"DEV"},"ancestors":[{"id":"9"}],`+
		`"version":{"number":%d,"when":"2026-11-30T13:00:00Z"},`+
		`"history":{"lastUpdated":{"when":"2026-11-30T13:00:00Z"}},`+
		`"body":{"storage":{"value":%q}},`+
		`"_links":{"base":"https://wiki.example.com","webui":"/spaces/DEV/pages/%s/Runbook"}}`,
		id, title, version, body, id)
}

// writeServer serves page 1 at version 7 and answers every write with a bumped page.
func writeServer(body string) func(w http.ResponseWriter, r *http.Request) {
	page := answerPage("1", "Runbook", body, 7)
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/rest/api/content/1" && r.Method == http.MethodGet:
			writeJSON(w, page)
		case r.URL.Path == "/rest/api/content" && r.Method == http.MethodGet:
			writeJSON(w, listFixture([]string{page}, 0, ""))
		case r.URL.Path == "/rest/api/content" && r.Method == http.MethodPost, r.URL.Path == "/rest/api/content/2" && r.Method == http.MethodGet:
			writeJSON(w, answerPage("2", "New page", body, 1))
		case r.Method == http.MethodPut:
			writeJSON(w, answerPage("1", "Runbook", body, 8))
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			failJSON(w, http.StatusNotFound, "no such page")
		}
	}
}

// writes returns every recorded request with this method.
func writes(c *canned, method string) []hit {
	var found []hit
	for _, got := range c.requests() {
		if got.method == method {
			found = append(found, got)
		}
	}
	return found
}

// oneWrite returns the single request with this method, failing when it was not sent once.
func oneWrite(t *testing.T, c *canned, method string) hit {
	t.Helper()
	found := writes(c, method)
	if len(found) != 1 {
		t.Fatalf("%s requests = %d, want 1: %v", method, len(found), c.requests())
	}
	return found[0]
}

// decodeSentTo decodes the single request with this method and asserts the path it went to.
func decodeSentTo(t *testing.T, c *canned, method, path string) sentRequest {
	t.Helper()
	got := oneWrite(t, c, method)
	if got.path != path {
		t.Fatalf("%s path = %q, want %q", method, got.path, path)
	}
	return decodeSent(t, got)
}

// decodeSent decodes one recorded request body.
func decodeSent(t *testing.T, got hit) sentRequest {
	t.Helper()
	var decoded sentRequest
	if err := json.Unmarshal(got.body, &decoded); err != nil {
		t.Fatalf("%s %s body = %q, not JSON: %v", got.method, got.path, got.body, err)
	}
	return decoded
}

// TestPageCreate covers FR-013: the POST carries type, title, space and a storage body.
func TestPageCreate(t *testing.T) {
	c := newCanned(t, writeServer(storageBody))
	code, stdout, stderr := run(t, "page", "create", "--space", "DEV", "--title", "New page", "--body", "# Deployment")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "id=2", "version=1",
		"url=https://wiki.example.com/spaces/DEV/pages/2/Runbook")
	sent := decodeSentTo(t, c, http.MethodPost, "/content")
	if sent.Type != "page" || sent.Title != "New page" || sent.Space.Key != "DEV" {
		t.Fatalf("sent = %+v, want type page, title \"New page\", space DEV", sent)
	}
	if len(sent.Ancestors) != 0 {
		t.Fatalf("ancestors = %v, want none without --parent", sent.Ancestors)
	}
	if sent.Body.Storage.Representation != "storage" {
		t.Fatalf("representation = %q, want storage", sent.Body.Storage.Representation)
	}
	wantContains(t, "body", sent.Body.Storage.Value, "<h1>Deployment</h1>")
}

// TestPageWriteJSON covers the JSON shape every write reports: the page it produced.
func TestPageWriteJSON(t *testing.T) {
	cases := []struct {
		name   string
		server func(t *testing.T) *canned
		args   []string
		fields []string
	}{
		{"create", writeServerCanned, []string{"page", "create", "--space", "DEV", "--title", "New page", "--body", "hi", "--format", "json"}, []string{"id", "version", "url", "space"}},
		{"update", writeServerCanned, []string{"page", "update", "1", "--body", "hi", "--format", "json"}, []string{"id", "version", "url"}},
		{"move", writeServerCanned, []string{"page", "move", "1", "--parent", "5", "--format", "json"}, []string{"id", "version", "url"}},
		{"copy", copyServer, []string{"page", "copy", "1", "--space", "OPS", "--title", "Copy", "--format", "json"}, []string{"id", "version", "url"}},
		{"delete", writeServerCanned, []string{"page", "delete", "1", "--force", "--format", "json"}, []string{"id"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.server(t)
			code, stdout, stderr := run(t, tc.args...)
			if code != int(errs.OK) {
				t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
			}
			var got map[string]any
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatalf("stdout = %q, not one JSON object: %v", stdout, err)
			}
			for _, field := range tc.fields {
				if got[field] == nil || got[field] == "" {
					t.Fatalf("%s = %v, want a value (%v)", field, got[field], got)
				}
			}
		})
	}
}

// writeServerCanned starts writeServer, which serves page 1 and answers every write.
func writeServerCanned(t *testing.T) *canned {
	t.Helper()
	return newCanned(t, writeServer(storageBody))
}

// TestPageCreateParent covers --parent: it becomes the one ancestor of the new page.
func TestPageCreateParent(t *testing.T) {
	c := newCanned(t, writeServer(storageBody))
	code, _, stderr := run(t, "page", "create", "--space", "DEV", "--title", "Child",
		"--parent", "5", "--body", "hi")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	sent := decodeSent(t, oneWrite(t, c, http.MethodPost))
	if len(sent.Ancestors) != 1 || sent.Ancestors[0].ID != "5" {
		t.Fatalf("ancestors = %v, want [{5}]", sent.Ancestors)
	}
}

// TestPageCreateBodyFormats covers D10: Markdown is converted, storage bypasses the converter.
func TestPageCreateBodyFormats(t *testing.T) {
	c := newCanned(t, writeServer(storageBody))
	code, _, stderr := run(t, "page", "create", "--space", "DEV", "--title", "Raw",
		"--body", "<p>kept</p>", "--body-format", "storage")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if value := decodeSent(t, oneWrite(t, c, http.MethodPost)).Body.Storage.Value; value != "<p>kept</p>" {
		t.Fatalf("body = %q, want the storage body untouched", value)
	}
}

// TestPageCreateUsageErrors covers every validation the create command owes before a request.
func TestPageCreateUsageErrors(t *testing.T) {
	cases := map[string][]string{
		"missing space":    {"page", "create", "--title", "T", "--body", "hi"},
		"missing title":    {"page", "create", "--space", "DEV", "--body", "hi"},
		"missing body":     {"page", "create", "--space", "DEV", "--title", "T"},
		"two body sources": {"page", "create", "--space", "DEV", "--title", "T", "--body", "hi", "--body-file", "x.md"},
		"empty body":       {"page", "create", "--space", "DEV", "--title", "T", "--body", "   "},
		"unknown format":   {"page", "create", "--space", "DEV", "--title", "T", "--body", "hi", "--body-format", "html"},
		"positional page":  {"page", "create", "extra", "--space", "DEV", "--title", "T", "--body", "hi"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			c := newCanned(t, writeServer(storageBody))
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

// TestPageUpdate covers FR-014: the PUT carries version+1, the new title and the storage body.
func TestPageUpdate(t *testing.T) {
	c := newCanned(t, writeServer(storageBody))
	code, stdout, stderr := run(t, "page", "update", "1", "--title", "Renamed", "--body", "# New",
		"--minor", "--version-comment", "tighten")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "id=1", "version=8")
	sent := decodeSentTo(t, c, http.MethodPut, "/content/1")
	if sent.Title != "Renamed" || sent.Space.Key != "DEV" || sent.Type != "page" {
		t.Fatalf("sent = %+v, want the new title in space DEV", sent)
	}
	if sent.Version.Number != 8 {
		t.Fatalf("version = %d, want 8 (the version read plus one)", sent.Version.Number)
	}
	if !sent.Version.MinorEdit || sent.Version.Message != "tighten" {
		t.Fatalf("version = %+v, want minor with the edit note", sent.Version)
	}
	wantContains(t, "body", sent.Body.Storage.Value, "<h1>New</h1>")
	if sent.Body.Storage.Representation != "storage" {
		t.Fatalf("representation = %q, want storage", sent.Body.Storage.Representation)
	}
}

// TestPageUpdateKeepsTitle covers the omitted --title: the current title goes back unchanged.
func TestPageUpdateKeepsTitle(t *testing.T) {
	c := newCanned(t, writeServer(storageBody))
	code, _, stderr := run(t, "page", "update", "--space", "DEV", "--title", "Runbook", "--body", "hi")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if sent := decodeSent(t, oneWrite(t, c, http.MethodPut)); sent.Title != "Runbook" {
		t.Fatalf("title = %q, want the current title", sent.Title)
	}
}

// TestPageUpdateBodyFormat covers --body-format storage: the body bypasses the converter.
func TestPageUpdateBodyFormat(t *testing.T) {
	c := newCanned(t, writeServer(storageBody))
	code, _, stderr := run(t, "page", "update", "1", "--body", "<p>raw</p>", "--body-format", "storage")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	sent := decodeSent(t, oneWrite(t, c, http.MethodPut))
	if sent.Body.Storage.Value != "<p>raw</p>" {
		t.Fatalf("body = %q, want the storage body untouched", sent.Body.Storage.Value)
	}
}

// TestPageUpdateUsageErrors covers the flags an update must reject before any request.
func TestPageUpdateUsageErrors(t *testing.T) {
	cases := map[string][]string{
		"space without title": {"page", "update", "--space", "DEV", "--body", "hi"},
		"ref and space":       {"page", "update", "1", "--space", "DEV", "--title", "T", "--body", "hi"},
		"no page":             {"page", "update", "--body", "hi"},
		"no body":             {"page", "update", "1", "--title", "T"},
		"two body sources":    {"page", "update", "1", "--body", "hi", "--body-file", "x.md"},
		"unknown format":      {"page", "update", "1", "--body", "hi", "--body-format", "html"},
		"bad reference":       {"page", "update", "nonsense", "--body", "hi"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			c := newCanned(t, writeServer(storageBody))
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

// TestPageUpdateVersionPin covers FR-015: a stale pin aborts before the PUT.
func TestPageUpdateVersionPin(t *testing.T) {
	c := newCanned(t, writeServer(storageBody))
	code, _, stderr := run(t, "page", "update", "1", "--body", "hi", "--version", "7")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	oneWrite(t, c, http.MethodPut)

	c = newCanned(t, writeServer(storageBody))
	code, stdout, stderr := run(t, "page", "update", "1", "--body", "hi", "--version", "6")
	if code != int(errs.Conflict) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Conflict, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty on a failure", stdout)
	}
	wantContains(t, "stderr", stderr, "version conflict", "6", "7")
	if got := writes(c, http.MethodPut); len(got) != 0 {
		t.Fatalf("PUT requests = %v, want none on a pinned mismatch", got)
	}
}

// TestPageUpdateConflict covers the state transition: a 409 on the PUT exits 7.
func TestPageUpdateConflict(t *testing.T) {
	newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			failJSON(w, http.StatusConflict, "Version mismatch")
			return
		}
		writeJSON(w, answerPage("1", "Runbook", storageBody, 7))
	})
	code, _, stderr := run(t, "page", "update", "1", "--body", "hi")
	if code != int(errs.Conflict) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Conflict, stderr)
	}
	wantContains(t, "stderr", stderr, "Version mismatch")
}

// TestPageUpdateReportsUpstream covers a 200 answer that is not JSON: exit 13.
func TestPageUpdateReportsUpstream(t *testing.T) {
	newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			_, _ = w.Write([]byte("<html>maintenance</html>"))
			return
		}
		writeJSON(w, answerPage("1", "Runbook", storageBody, 7))
	})
	code, _, stderr := run(t, "page", "update", "1", "--body", "hi")
	if code != int(errs.Upstream) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Upstream, stderr)
	}
	wantContains(t, "stderr", stderr, "not JSON")
}

// oneRegion returns the bytes two bodies differ in, from the shared head and tail.
func oneRegion(before, after string) (removed, added string) {
	head := 0
	for head < len(before) && head < len(after) && before[head] == after[head] {
		head++
	}
	tail := 0
	for tail < len(before)-head && tail < len(after)-head &&
		before[len(before)-1-tail] == after[len(after)-1-tail] {
		tail++
	}
	return before[head : len(before)-tail], after[head : len(after)-tail]
}

// sectionBody is three sections deep, so a splice has neighbors to leave alone.
const sectionBody = `<h1>Intro</h1><p>hello</p><h1>Details</h1><p>old details</p>` +
	`<h2>Sub</h2><p>sub</p><h1>End</h1><p>bye</p>`

// TestPageUpdateSection covers FR-016: only the target section's body changes.
func TestPageUpdateSection(t *testing.T) {
	c := newCanned(t, writeServer(sectionBody))
	code, _, stderr := run(t, "page", "update", "1", "--section", "Details", "--body", "new details")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	sent := decodeSent(t, oneWrite(t, c, http.MethodPut))
	removed, added := oneRegion(sectionBody, sent.Body.Storage.Value)
	if !strings.HasPrefix(removed, "old details") || !strings.HasPrefix(added, "new details") {
		t.Fatalf("removed %q, added %q, want the target section body swapped", removed, added)
	}
	// Everything outside the one region round-trips byte for byte (SC-004).
	head, tail := "<h1>Intro</h1><p>hello</p><h1>Details</h1>", "<h1>End</h1><p>bye</p>"
	if !strings.HasPrefix(sent.Body.Storage.Value, head) || !strings.HasSuffix(sent.Body.Storage.Value, tail) {
		t.Fatalf("body = %q, want the neighbors untouched", sent.Body.Storage.Value)
	}
	if sent.Version.Number != 8 {
		t.Fatalf("version = %d, want 8", sent.Version.Number)
	}
}

// TestPageUpdateSectionRejectedHeadings covers the usage errors a section target owes.
func TestPageUpdateSectionRejectedHeadings(t *testing.T) {
	cases := map[string]string{
		"unknown heading": "Nope",
		"page title":      "Runbook",
		"duplicate":       "Sub",
	}
	for name, heading := range cases {
		t.Run(name, func(t *testing.T) {
			body := sectionBody
			if heading == "Sub" {
				body = `<h1>Sub</h1><p>a</p><h1>Sub</h1><p>b</p>`
			}
			c := newCanned(t, writeServer(body))
			code, _, stderr := run(t, "page", "update", "1", "--section", heading, "--body", "x")
			if code != int(errs.Usage) {
				t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
			}
			wantContains(t, "stderr", stderr, heading)
			if got := writes(c, http.MethodPut); len(got) != 0 {
				t.Fatalf("PUT requests = %v, want none", got)
			}
		})
	}
}

// TestPageUpdateSectionDryRun covers --section with --dry-run: the spliced PUT is printed, unsent.
func TestPageUpdateSectionDryRun(t *testing.T) {
	c := newCanned(t, writeServer(sectionBody))
	code, stdout, stderr := run(t, "page", "update", "1", "--section", "Details", "--body", "new details", "--dry-run")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "PUT /rest/api/content/1", "new details", "Intro",
		`"representation":"storage"`)
	wantMissing(t, "stdout", stdout, "old details")
	if got := writes(c, http.MethodPut); len(got) != 0 {
		t.Fatalf("PUT requests = %v, want none", got)
	}
}

// TestPageDelete covers FR-017: --force deletes, and a dry run prints the DELETE unsent.
func TestPageDelete(t *testing.T) {
	c := newCanned(t, writeServer(storageBody))
	code, stdout, stderr := run(t, "page", "delete", "1", "--force")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if stdout != "id=1\n" {
		t.Fatalf("stdout = %q, want the deleted id", stdout)
	}
	if got := oneWrite(t, c, http.MethodDelete); got.path != "/content/1" {
		t.Fatalf("path = %q, want /content/1", got.path)
	}

	c = newCanned(t, writeServer(storageBody))
	code, stdout, stderr = run(t, "page", "delete", "1", "--force", "--dry-run")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "DELETE /rest/api/content/1")
	if got := writes(c, http.MethodDelete); len(got) != 0 {
		t.Fatalf("DELETE requests = %v, want none", got)
	}
}

// TestPageMove covers FR-018: the PUT carries the new parent, space and a bumped version.
func TestPageMove(t *testing.T) {
	c := newCanned(t, writeServer(storageBody))
	code, stdout, stderr := run(t, "page", "move", "1", "--parent", "5", "--space", "OPS")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "id=1", "version=8")
	sent := decodeSentTo(t, c, http.MethodPut, "/content/1")
	if len(sent.Ancestors) != 1 || sent.Ancestors[0].ID != "5" {
		t.Fatalf("ancestors = %v, want [{5}]", sent.Ancestors)
	}
	if sent.Space.Key != "OPS" {
		t.Fatalf("space = %q, want OPS", sent.Space.Key)
	}
	if sent.Version.Number != 8 {
		t.Fatalf("version = %d, want 8", sent.Version.Number)
	}
}

// TestPageMoveErrors covers the destination validation, the version pin and a 409.
func TestPageMoveErrors(t *testing.T) {
	t.Run("no destination", func(t *testing.T) {
		c := newCanned(t, writeServer(storageBody))
		code, _, stderr := run(t, "page", "move", "1")
		if code != int(errs.Usage) {
			t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
		}
		wantContains(t, "stderr", stderr, "--parent")
		if got := c.requests(); len(got) != 0 {
			t.Fatalf("requests = %v, want none", got)
		}
	})
	t.Run("stale version", func(t *testing.T) {
		c := newCanned(t, writeServer(storageBody))
		code, _, stderr := run(t, "page", "move", "1", "--parent", "5", "--version", "6")
		if code != int(errs.Conflict) {
			t.Fatalf("code = %d, want %d (%q)", code, errs.Conflict, stderr)
		}
		wantContains(t, "stderr", stderr, "version conflict")
		if got := writes(c, http.MethodPut); len(got) != 0 {
			t.Fatalf("PUT requests = %v, want none", got)
		}
	})
	t.Run("server conflict", func(t *testing.T) {
		newCanned(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPut {
				failJSON(w, http.StatusConflict, "Version mismatch")
				return
			}
			writeJSON(w, answerPage("1", "Runbook", storageBody, 7))
		})
		code, _, stderr := run(t, "page", "move", "1", "--parent", "5")
		if code != int(errs.Conflict) {
			t.Fatalf("code = %d, want %d (%q)", code, errs.Conflict, stderr)
		}
	})
}

// copyServer serves page 1 with one attachment and answers the copy requests.
func copyServer(t *testing.T) *canned {
	t.Helper()
	return newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/rest/api/content/1":
			writeJSON(w, answerPage("1", "Runbook", storageBody, 7))
		case r.URL.Path == "/rest/api/content/1/child/attachment" && r.Method == http.MethodGet:
			writeJSON(w, listFixture([]string{`{"id":"11","title":"run.sh","version":{"number":1},` +
				`"_links":{"download":"/download/attachments/1/run.sh"}}`}, 0, ""))
		case r.URL.Path == "/download/attachments/1/run.sh":
			_, _ = w.Write([]byte("#!/bin/sh\n"))
		case r.URL.Path == "/rest/api/content" && r.Method == http.MethodPost, r.URL.Path == "/rest/api/content/2" && r.Method == http.MethodGet:
			writeJSON(w, answerPage("2", "Copy", storageBody, 1))
		default:
			writeJSON(w, "{}")
		}
	})
}

// TestPageCopy covers FR-018: the create carries the new space, title and the source body.
func TestPageCopy(t *testing.T) {
	c := copyServer(t)
	code, stdout, stderr := run(t, "page", "copy", "1", "--space", "OPS", "--title", "Copy", "--parent", "5")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "id=2")
	sent := decodeSent(t, oneWrite(t, c, http.MethodPost))
	if sent.Title != "Copy" || sent.Space.Key != "OPS" {
		t.Fatalf("sent = %+v, want Copy in OPS", sent)
	}
	if len(sent.Ancestors) != 1 || sent.Ancestors[0].ID != "5" {
		t.Fatalf("ancestors = %v, want [{5}]", sent.Ancestors)
	}
	wantContains(t, "body", sent.Body.Storage.Value, "Deploy")
	// The reference is read to find the page, and Copy reads the source body itself.
	if got := writes(c, http.MethodGet); len(got) != 3 || got[2].path != "/content/2" {
		t.Fatalf("GET requests = %d, want two source reads and destination refresh: %v", len(got), got)
	}
}

// TestPageCopyWithAttachments covers --with-attachments: one upload per source file.
func TestPageCopyWithAttachments(t *testing.T) {
	c := copyServer(t)
	code, _, stderr := run(t, "page", "copy", "1", "--space", "OPS", "--title", "Copy", "--with-attachments")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	uploads := writes(c, http.MethodPost)
	if len(uploads) != 2 {
		t.Fatalf("POST requests = %d, want the create and one upload: %v", len(uploads), uploads)
	}
	if uploads[1].path != "/content/2/child/attachment" {
		t.Fatalf("upload path = %q, want the copy's attachment collection", uploads[1].path)
	}
}

// TestPageCopyErrors covers the required destination flags and the dry run.
func TestPageCopyErrors(t *testing.T) {
	cases := map[string][]string{
		"missing space": {"page", "copy", "1", "--title", "Copy"},
		"missing title": {"page", "copy", "1", "--space", "OPS"},
		"no reference":  {"page", "copy", "--space", "OPS", "--title", "Copy"},
		"bad reference": {"page", "copy", "nonsense", "--space", "OPS", "--title", "Copy"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			c := copyServer(t)
			code, _, stderr := run(t, args...)
			if code != int(errs.Usage) {
				t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
			}
			if got := c.requests(); len(got) != 0 {
				t.Fatalf("requests = %v, want none", got)
			}
		})
	}
	t.Run("dry run prints the create only", func(t *testing.T) {
		c := copyServer(t)
		code, stdout, stderr := run(t, "page", "copy", "1", "--space", "OPS", "--title", "Copy",
			"--with-attachments", "--dry-run")
		if code != int(errs.OK) {
			t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
		}
		wantContains(t, "stdout", stdout, "POST /rest/api/content", `"title":"Copy"`)
		if got := writes(c, http.MethodPost); len(got) != 0 {
			t.Fatalf("POST requests = %v, want none", got)
		}
	})
}

// sentRestrictions is the decoded body of one restriction PUT.
type sentRestrictions struct {
	User  []struct{ Name string } `json:"user"`
	Group []struct{ Name string } `json:"group"`
}

// restrictionsServer answers the read of page 1 and every restriction write.
func restrictionsServer(t *testing.T) *canned {
	t.Helper()
	return newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/rest/api/content/1":
			writeJSON(w, answerPage("1", "Runbook", storageBody, 7))
		case r.URL.Path == "/rest/api/content/1/restriction/byOperation":
			writeJSON(w, restrictionsFixture)
		case r.Method == http.MethodPut:
			writeJSON(w, "{}")
		default:
			failJSON(w, http.StatusNotFound, "no such page")
		}
	})
}

// restrictionBodies decodes every restriction PUT, keyed by its operation.
func restrictionBodies(t *testing.T, c *canned) map[string]sentRestrictions {
	t.Helper()
	out := map[string]sentRestrictions{}
	for _, got := range writes(c, http.MethodPut) {
		var decoded sentRestrictions
		if err := json.Unmarshal(got.body, &decoded); err != nil {
			t.Fatalf("%s body = %q, not JSON: %v", got.path, got.body, err)
		}
		out[got.path[strings.LastIndex(got.path, "/")+1:]] = decoded
	}
	return out
}

// names flattens a decoded restriction list.
func (s sentRestrictions) names(groups bool) string {
	list := s.User
	if groups {
		list = s.Group
	}
	names := make([]string, len(list))
	for i, entry := range list {
		names[i] = entry.Name
	}
	return strings.Join(names, ",")
}

// TestPageRestrictionsSet covers FR-019: each flag reaches its operation, empty flags clear.
func TestPageRestrictionsSet(t *testing.T) {
	c := restrictionsServer(t)
	code, stdout, stderr := run(t, "page", "restrictions", "set", "1",
		"--read-users", "alice,bob", "--read-groups", "dev", "--edit-users", "carol")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, "read users=alice groups=dev")
	sent := restrictionBodies(t, c)
	if got := sent["read"].names(false); got != "alice,bob" {
		t.Fatalf("read users = %q, want alice,bob", got)
	}
	if got := sent["read"].names(true); got != "dev" {
		t.Fatalf("read groups = %q, want dev", got)
	}
	if got := sent["update"].names(false); got != "carol" {
		t.Fatalf("update users = %q, want carol", got)
	}
	if got := sent["update"].names(true); got != "" {
		t.Fatalf("update groups = %q, want none", got)
	}

	code, stdout, stderr = run(t, "page", "restrictions", "set", "1", "--read-users", "alice", "--format", "json")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout = %q, not one JSON object: %v", stdout, err)
	}
	if got["read"] == nil || got["update"] == nil {
		t.Fatalf("json = %v, want both operations", got)
	}
}

// TestPageRestrictionsSetClears covers the documented rule: omitted flags remove restrictions.
func TestPageRestrictionsSetClears(t *testing.T) {
	c := restrictionsServer(t)
	code, _, stderr := run(t, "page", "restrictions", "set", "1")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	for operation, sent := range restrictionBodies(t, c) {
		if len(sent.User) != 0 || len(sent.Group) != 0 {
			t.Fatalf("%s = %+v, want empty lists that clear the restrictions", operation, sent)
		}
	}
	code, stdout, stderr := run(t, "page", "restrictions", "set", "--help")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "help", stdout, "REMOVES")
}

// TestPageRestrictionsSetDryRun covers --dry-run: both PUTs printed, none sent.
func TestPageRestrictionsSetDryRun(t *testing.T) {
	c := restrictionsServer(t)
	code, stdout, stderr := run(t, "page", "restrictions", "set", "1",
		"--read-users", "alice", "--edit-groups", "dev", "--dry-run")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout,
		"PUT /rest/api/content/1/restriction/byOperation/read",
		"PUT /rest/api/content/1/restriction/byOperation/update", `"name":"alice"`, `"name":"dev"`)
	if got := writes(c, http.MethodPut); len(got) != 0 {
		t.Fatalf("PUT requests = %v, want none", got)
	}
}

// TestPageGetConversionParity covers SC-009 at the CLI boundary: the storage-macro fixture prints
// the golden Markdown and the same dropped-element count the converter reports.
func TestPageGetConversionParity(t *testing.T) {
	fixtureDir := filepath.Join("..", "content", "md", "testdata")
	body, err := os.ReadFile(filepath.Join(fixtureDir, "storage-macro.html"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	golden, err := os.ReadFile(filepath.Join(fixtureDir, "storage-macro.golden.md"))
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	converted, err := md.ConvertStorage(body, md.Options{})
	if err != nil {
		t.Fatalf("convert fixture: %v", err)
	}
	if len(converted.Dropped) == 0 {
		t.Fatal("the fixture must drop something, or the note never prints")
	}
	newCanned(t, fixture(map[string]string{"/content/1": pageFixture("1", "Runbook", string(body))}))
	code, stdout, stderr := run(t, "page", "get", "1", "--max-bytes", "0")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	wantContains(t, "stdout", stdout, strings.TrimSpace(string(golden)))
	wantContains(t, "stderr", stderr, "conversion dropped: "+strings.Join(converted.Dropped, ", "))
}

// droppedBody is Markdown carrying two storage-only elements the write direction cannot express.
const droppedBody = `<ac:structured-macro ac:name="info"><ac:rich-text-body>hi</ac:rich-text-body>` +
	`</ac:structured-macro>`

// TestWriteReportsDroppedElements covers D5: the write direction names what it had to escape.
func TestWriteReportsDroppedElements(t *testing.T) {
	cases := map[string][]string{
		"create":  {"page", "create", "--space", "DEV", "--title", "New page", "--body", droppedBody},
		"update":  {"page", "update", "1", "--body", droppedBody},
		"section": {"page", "update", "1", "--section", "Details", "--body", droppedBody},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			newCanned(t, writeServer(sectionBody))
			code, _, stderr := run(t, args...)
			if code != int(errs.OK) {
				t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
			}
			wantContains(t, "stderr", stderr, "conversion dropped: ac:rich-text-body, ac:structured-macro")
		})
	}
}

// TestWritePlainMarkdownStaysQuiet covers the same path with nothing to report.
func TestWritePlainMarkdownStaysQuiet(t *testing.T) {
	newCanned(t, writeServer(sectionBody))
	code, _, stderr := run(t, "page", "create", "--space", "DEV", "--title", "New page", "--body", "# Deploy")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want nothing for plain markdown", stderr)
	}
}
