package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
)

// pair serves two pages, the second of which always answers 500.
func pair(t *testing.T) (first, broken *httptest.Server) {
	t.Helper()
	first = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, pageHTML)
	}))
	t.Cleanup(first.Close)
	broken = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(broken.Close)
	return first, broken
}

func TestContextRendersSections(t *testing.T) {
	inTempHome(t)
	first, _ := pair(t)
	code, out, errOut := runAgain(t, "context", first.URL, first.URL+"/two")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if strings.Count(out, "## Garden tools") != 2 {
		t.Fatalf("sections missing:\n%s", out)
	}
	if strings.Contains(out, "fetch failed") {
		t.Fatalf("unexpected failure section:\n%s", out)
	}
}

func TestContextFailureReturnsOne(t *testing.T) {
	inTempHome(t)
	first, broken := pair(t)
	code, out, _ := runAgain(t, "context", first.URL, broken.URL)
	if code != int(errs.Failure) {
		t.Fatalf("exit = %d, want 1", code)
	}
	if !strings.Contains(out, "[fetch failed: ") {
		t.Fatalf("failure section missing:\n%s", out)
	}
	if !strings.Contains(out, "## Garden tools") {
		t.Fatalf("the good page was lost:\n%s", out)
	}
}

func TestContextJSONLLinesInInputOrder(t *testing.T) {
	inTempHome(t)
	first, broken := pair(t)
	code, out, _ := runAgain(t, "context", first.URL, broken.URL, "--format=jsonl")
	if code != int(errs.Failure) {
		t.Fatalf("exit = %d, want 1", code)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines = %d:\n%s", len(lines), out)
	}
	var firstLine output.Envelope
	if err := json.Unmarshal([]byte(lines[0]), &firstLine); err != nil {
		t.Fatalf("line 1: %v", err)
	}
	var secondLine output.ErrorEnvelope
	if err := json.Unmarshal([]byte(lines[1]), &secondLine); err != nil {
		t.Fatalf("line 2: %v", err)
	}
	if secondLine.Code != int(errs.Network) || secondLine.URL != broken.URL {
		t.Fatalf("error envelope = %+v", secondLine)
	}
}

func TestContextNeedsAURL(t *testing.T) {
	inTempHome(t)
	code, _, errOut := runAgain(t, "context")
	if code != int(errs.Usage) {
		t.Fatalf("exit = %d, want usage", code)
	}
	if !strings.Contains(errOut, "at least one URL") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestSubmitFormEncodesTheBody(t *testing.T) {
	inTempHome(t)
	var (
		method, contentType, body string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		contentType = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "accepted")
	}))
	defer srv.Close()

	code, out, errOut := runAgain(t, "submit", srv.URL, "--form", "q=widget", "--form", "page=2")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if method != http.MethodPost {
		t.Fatalf("method = %q", method)
	}
	if !strings.HasPrefix(contentType, "application/x-www-form-urlencoded") {
		t.Fatalf("content type = %q", contentType)
	}
	if body != "page=2&q=widget" {
		t.Fatalf("body = %q", body)
	}
	if !strings.Contains(out, "accepted") {
		t.Fatalf("output = %q", out)
	}
}

func TestSubmitMultipart(t *testing.T) {
	inTempHome(t)
	var contentType, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		contentType = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		fmt.Fprint(w, "ok")
	}))
	defer srv.Close()

	code, _, errOut := runAgain(t, "submit", srv.URL, "--multipart", "field=value")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.HasPrefix(contentType, "multipart/form-data; boundary=") {
		t.Fatalf("content type = %q", contentType)
	}
	if !strings.Contains(body, "value") || !strings.Contains(body, `name="field"`) {
		t.Fatalf("body = %q", body)
	}
}

func TestSubmitDataAndMethod(t *testing.T) {
	inTempHome(t)
	var method, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		fmt.Fprint(w, "done")
	}))
	defer srv.Close()

	code, _, errOut := runAgain(t, "submit", srv.URL, "--method", "PUT", "--data", `{"a":1}`)
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if method != http.MethodPut || body != `{"a":1}` {
		t.Fatalf("method = %q body = %q", method, body)
	}
}

// TestContextSendsEachInstanceItsOwnToken covers FR-027 and SC-009: in one run
// every request carries only the token of the instance it is addressed to.
func TestContextSendsEachInstanceItsOwnToken(t *testing.T) {
	home := inTempHome(t)
	project := filepath.Join(home, "project")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	firstLog, secondLog := &headerLog{}, &headerLog{}
	first := httptest.NewServer(confluenceAnswer("First Runbook", firstLog))
	defer first.Close()
	second := httptest.NewServer(confluenceAnswer("Second Runbook", secondLog))
	defer second.Close()
	settingsFixture(t, project,
		"[[confluence.instances]]\nurl = \""+first.URL+"\"\ntoken = \"token-a\"\n"+
			"[[confluence.instances]]\nurl = \""+second.URL+"\"\ntoken = \"token-b\"\n", 0o600)
	t.Chdir(project)

	code, out, errOut := runAgain(t, "context",
		first.URL+"/pages/11/First", second.URL+"/pages/22/Second")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, "First Runbook") || !strings.Contains(out, "Second Runbook") {
		t.Fatalf("both pages must appear:\n%s", out)
	}
	checkOnlyToken(t, "first", firstLog.all(), "Bearer token-a")
	checkOnlyToken(t, "second", secondLog.all(), "Bearer token-b")
}

// checkOnlyToken asserts every request of one instance carried its own token.
func checkOnlyToken(t *testing.T, name string, seen []http.Header, want string) {
	t.Helper()
	if len(seen) != 2 {
		t.Fatalf("%s instance saw %d requests, want the page and its content interface", name, len(seen))
	}
	for _, header := range seen {
		if got := header.Get("Authorization"); got != want {
			t.Fatalf("%s instance received %q, want %q", name, got, want)
		}
	}
}

// parallelRunbook is body text long enough for the quality gate to accept it.
const parallelRunbook = "The release runbook keeps the steps in order, the owners named and the rollback " +
	"path short, so anyone on call can follow it without asking around. Read it before you " +
	"touch production, and update it in the same change that alters the procedure."

// batchPageDelay makes a sequential run of the fixture exceed the time budget.
const batchPageDelay = 300 * time.Millisecond

// pageServer serves one Confluence page per numeric identity, every one of them
// after a delay, and fails the identity the caller names.
func pageServer(t *testing.T, count int, brokenID string) []string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(batchPageDelay)
		id := numericSegment(r.URL.Path)
		if id == brokenID {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		answerRunbook(w, r, id)
	}))
	t.Cleanup(srv.Close)
	urls := make([]string, 0, count)
	for i := 1; i <= count; i++ {
		urls = append(urls, fmt.Sprintf("%s/spaces/DOC/pages/%d/Runbook", srv.URL, i))
	}
	return urls
}

// numericSegment returns the first all-digit path segment of a fixture request.
func numericSegment(rawPath string) string {
	for _, part := range strings.Split(strings.Trim(rawPath, "/"), "/") {
		if _, err := strconv.Atoi(part); err == nil {
			return part
		}
	}
	return ""
}

// answerRunbook serves one page and its content interface.
func answerRunbook(w http.ResponseWriter, r *http.Request, id string) {
	title := "Runbook " + id
	if strings.HasPrefix(r.URL.Path, "/rest/api/content/") {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":%q,"title":%q,"body":{"view":{"value":"<p>%s</p>"}}}`, id, title, parallelRunbook)
		return
	}
	w.Header().Set("Content-Type", "text/html")
	fmt.Fprintf(w, "<html><head><title>%s</title></head><body><article><p>%s</p></article></body></html>",
		title, parallelRunbook)
}

// batchLine is the part of a JSONL line the batch test reads.
type batchLine struct {
	URL      string `json:"url"`
	Provider string `json:"provider"`
	Code     int    `json:"code"`
}

// TestContextFetchesTwentyConfluencePages covers FR-018 and SC-005: twenty
// Confluence URLs are fetched in parallel, one result per URL, and the failure of
// one page keeps the other nineteen.
func TestContextFetchesTwentyConfluencePages(t *testing.T) {
	inTempHome(t)
	const count = 20
	urls := pageServer(t, count, "13")
	start := time.Now()
	code, out, errOut := runAgain(t, append([]string{"context", "--format=jsonl"}, urls...)...)
	elapsed := time.Since(start)
	if elapsed > 10*time.Second {
		t.Fatalf("twenty pages took %s, want under ten seconds", elapsed)
	}
	if code != int(errs.Failure) {
		t.Fatalf("exit = %d, want %d with one failed page: %s", code, errs.Failure, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != count {
		t.Fatalf("lines = %d, want one result per URL:\n%s", len(lines), out)
	}
	succeeded, failed := countBatchLines(t, lines, urls[12])
	if succeeded != count-1 || failed != 1 {
		t.Fatalf("succeeded = %d, failed = %d, want %d and 1", succeeded, failed, count-1)
	}
}

// countBatchLines asserts one line per URL and returns the success and failure
// counts, naming the page the batch had to fail.
func countBatchLines(t *testing.T, lines []string, brokenURL string) (succeeded, failed int) {
	t.Helper()
	for _, line := range lines {
		var entry batchLine
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("line is not an envelope: %v\n%s", err, line)
		}
		if entry.URL == brokenURL {
			if entry.Code != int(errs.Network) {
				t.Fatalf("the failed page reported code %d, want %d: %s", entry.Code, errs.Network, line)
			}
			failed++
			continue
		}
		if entry.Provider != "confluence" {
			t.Fatalf("%s came back with provider %q: %s", entry.URL, entry.Provider, line)
		}
		succeeded++
	}
	return succeeded, failed
}
