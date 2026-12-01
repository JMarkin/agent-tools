package embedded

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// readFixture loads one testdata page.
func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestExtractLDJSON(t *testing.T) {
	t.Parallel()
	doc, err := Extract(readFixture(t, "ldjson.html"))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if doc.Title != "Embedded payloads in practice" {
		t.Fatalf("title = %q", doc.Title)
	}
	if doc.Byline != "Ada Lovelace" {
		t.Fatalf("byline = %q", doc.Byline)
	}
	if doc.Provider != Provider || doc.Classification != content.ClassContent {
		t.Fatalf("provider = %q, classification = %q", doc.Provider, doc.Classification)
	}
	want := "# Embedded payloads in practice\n\n" +
		"First paragraph of the article body.\n\n" +
		"Second paragraph of the article body."
	if doc.Markdown != want {
		t.Fatalf("markdown = %q, want %q", doc.Markdown, want)
	}
}

func TestExtractNextData(t *testing.T) {
	t.Parallel()
	doc, err := Extract(readFixture(t, "next_data.html"))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if doc.Title != "Next data page" {
		t.Fatalf("title = %q", doc.Title)
	}
	if !strings.HasPrefix(doc.Markdown, "# Next data page\n\n") {
		t.Fatalf("markdown misses the heading: %q", doc.Markdown)
	}
	body := strings.Index(doc.Markdown, "The body field is the longest text")
	shorter := strings.Index(doc.Markdown, "The Next.js content field")
	if body < 0 || shorter < 0 {
		t.Fatalf("markdown misses a value: %q", doc.Markdown)
	}
	if body > shorter {
		t.Fatal("the longest value is not first")
	}
}

func TestExtractScriptBlob(t *testing.T) {
	t.Parallel()
	doc, err := Extract(readFixture(t, "blob.html"))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if doc.Title != "Blob page" {
		t.Fatalf("title = %q", doc.Title)
	}
	if !strings.HasPrefix(doc.Markdown, "# Blob page\n\n") {
		t.Fatalf("markdown misses the heading: %q", doc.Markdown)
	}
	if !strings.Contains(doc.Markdown, "The inline state blob repeats the page text") {
		t.Fatalf("markdown misses the blob text: %q", doc.Markdown)
	}
}

func TestExtractNothing(t *testing.T) {
	t.Parallel()
	_, err := Extract(readFixture(t, "nothing.html"))
	if errs.CodeOf(err) != errs.Unreadable {
		t.Fatalf("code = %v, want unreadable", errs.CodeOf(err))
	}
	if !strings.Contains(err.Error(), "no embedded payload") {
		t.Fatalf("error = %v", err)
	}
}

func TestExtractSizeGuard(t *testing.T) {
	t.Parallel()
	payload := `{"page":{"title":"Huge","text":"` + strings.Repeat("x", maxScript) + `"}}`
	body := []byte(`<html><body><script>window.__INITIAL_STATE__ = ` + payload + `;</script></body></html>`)
	if len(body) <= maxScript {
		t.Fatalf("fixture is %d bytes, want more than %d", len(body), maxScript)
	}
	if _, err := Extract(body); errs.CodeOf(err) != errs.Unreadable {
		t.Fatalf("oversized script was mined: %v", err)
	}
}

func TestExtractPrefersLDJSON(t *testing.T) {
	t.Parallel()
	body := []byte(`<html><head>
	<script type="application/ld+json">{"@type":"Article","headline":"LD title","articleBody":"LD body."}</script>
	<script id="__NEXT_DATA__" type="application/json">{"title":"Next title","content":"` +
		strings.Repeat("next ", 60) + `"}</script>
	</head><body></body></html>`)
	doc, err := Extract(body)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if doc.Title != "LD title" {
		t.Fatalf("title = %q, want the JSON-LD one", doc.Title)
	}
}

func TestAvailable(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		body []byte
		want bool
	}{
		{"ldjson", readFixture(t, "ldjson.html"), true},
		{"next", readFixture(t, "next_data.html"), true},
		{"blob", readFixture(t, "blob.html"), true},
		{"nothing", readFixture(t, "nothing.html"), false},
		{"empty", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := Available(tc.body); got != tc.want {
				t.Fatalf("Available() = %v, want %v", got, tc.want)
			}
		})
	}
}
