package html

import (
	"flag"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	libhtmlmd "git.jmarkin.ru/jmarkin/agent-tools/lib/htmlmd"
)

// update rewrites the golden files: go test ./internal/content/html -update
var update = flag.Bool("update", false, "update golden files")

// fixtures maps each golden file to the options it is converted with.
var fixtures = map[string]Options{
	"article":      {},
	"docs":         {},
	"forum":        {},
	"listing":      {},
	"table":        {},
	"gallery":      {},
	"javascript":   {},
	"nested":       {},
	"boilerplate":  {},
	"unicode":      {},
	"minimal":      {},
	"attributes":   {},
	"decorations":  {},
	"illustration": {},
}

func TestGolden(t *testing.T) {
	t.Parallel()
	base, err := url.Parse("https://example.com/blog/post")
	if err != nil {
		t.Fatal(err)
	}
	for name := range fixtures {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkGolden(t, name, base)
		})
	}
}

// checkGolden converts one fixture and compares it with its golden file.
func checkGolden(t *testing.T, name string, base *url.URL) {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name+".html"))
	if err != nil {
		t.Fatal(err)
	}
	opts := fixtures[name]
	opts.BaseURL = base
	doc, err := Convert(body, opts)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	goldenPath := filepath.Join("testdata", name+".golden.md")
	if *update {
		if err := os.WriteFile(goldenPath, []byte(doc.Markdown+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("missing golden file, run with -update: %v", err)
	}
	if got := doc.Markdown + "\n"; got != string(want) {
		t.Fatalf("markdown differs from %s:\n--- got ---\n%s\n--- want ---\n%s", goldenPath, got, want)
	}
}

func TestBoilerplateIsDropped(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join("testdata", "boilerplate.html"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Convert(body, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"Subscribe", "Buy something", "Impressum", "Home | Docs"} {
		if strings.Contains(doc.Markdown, unwanted) {
			t.Fatalf("boilerplate %q survived:\n%s", unwanted, doc.Markdown)
		}
	}
	if !strings.Contains(doc.Markdown, "Release 2.4") {
		t.Fatalf("article body lost:\n%s", doc.Markdown)
	}
}

func TestMetadata(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join("testdata", "article.html"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Convert(body, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Title != "Go 1.26 lands generics fixes — The Daily Byte" {
		t.Fatalf("title = %q", doc.Title)
	}
	if doc.Byline != "Ada Lovelace" {
		t.Fatalf("byline = %q", doc.Byline)
	}
	if doc.Lang != "en" {
		t.Fatalf("lang = %q", doc.Lang)
	}
	if doc.SiteName != "The Daily Byte" {
		t.Fatalf("site name = %q", doc.SiteName)
	}
	if doc.Meta["canonical"] != "https://news.example.com/go126" {
		t.Fatalf("canonical = %q", doc.Meta["canonical"])
	}
}

func TestLinksAreAbsolute(t *testing.T) {
	t.Parallel()
	base, _ := url.Parse("https://example.com/docs/page")
	body, err := os.ReadFile(filepath.Join("testdata", "article.html"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Convert(body, Options{BaseURL: base})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, link := range doc.Links {
		if strings.HasPrefix(link, "/") {
			t.Fatalf("relative link survived: %q", link)
		}
		if link == "https://example.com/release-notes" {
			found = true
		}
	}
	if !found {
		t.Fatalf("absolute link missing from %v", doc.Links)
	}
}

func TestReadabilityExtraction(t *testing.T) {
	t.Parallel()
	base, _ := url.Parse("https://example.com/blog/post")
	body, err := os.ReadFile(filepath.Join("testdata", "forum.html"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := Convert(body, Options{BaseURL: base})
	if err != nil {
		t.Fatal(err)
	}
	forced, err := Convert(body, Options{BaseURL: base, Readability: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(forced.Markdown, "ClientHello") {
		t.Fatalf("readability lost the answer:\n%s", forced.Markdown)
	}
	if len(forced.Markdown) > len(plain.Markdown)*2 {
		t.Fatalf("readability grew the output: %d vs %d bytes", len(forced.Markdown), len(plain.Markdown))
	}
}

func TestReadabilityFallsBackOnEmptyDocument(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join("testdata", "minimal.html"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Convert(body, Options{Readability: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc.Markdown, "Just one paragraph") {
		t.Fatalf("fallback lost the body:\n%s", doc.Markdown)
	}
}

func TestStripExtraSelector(t *testing.T) {
	t.Parallel()
	body := []byte(`<html><body><main><p>keep</p><div class="promo">drop</div></main></body></html>`)
	doc, err := Convert(body, Options{Strip: []string{".promo"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(doc.Markdown, "drop") || !strings.Contains(doc.Markdown, "keep") {
		t.Fatalf("markdown = %q", doc.Markdown)
	}
}

func TestDecorationsAreDropped(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join("testdata", "decorations.html"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Convert(body, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"img.shields.io", "](#install)"} {
		if strings.Contains(doc.Markdown, unwanted) {
			t.Fatalf("decoration %q survived:\n%s", unwanted, doc.Markdown)
		}
	}
	if !strings.Contains(doc.Markdown, "[![ci](https://example.com/badge.svg)](https://example.com/actions)") {
		t.Fatalf("code block lost its literal badge markup:\n%s", doc.Markdown)
	}
}

func TestTidyDropsEmptyLinkLines(t *testing.T) {
	t.Parallel()
	if got, want := libhtmlmd.Tidy("a\n\n[](#install)\n\n[](http://github.com#yara-x)\n\nb"), "a\n\nb"; got != want {
		t.Fatalf("tidy = %q, want %q", got, want)
	}
}

func TestIllustrationSurvives(t *testing.T) {
	t.Parallel()
	base, _ := url.Parse("https://example.com/blog/post")
	body, err := os.ReadFile(filepath.Join("testdata", "illustration.html"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Convert(body, Options{BaseURL: base})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc.Markdown, "![p99 latency per region over one week](https://example.com/img/latency-by-region.png)") {
		t.Fatalf("illustration dropped:\n%s", doc.Markdown)
	}
	if !strings.Contains(doc.Markdown, "![Acme logo](https://example.com/img/acme.png)") {
		t.Fatalf("table cell logo dropped:\n%s", doc.Markdown)
	}
}

func TestInvalidHTMLIsUnreadable(t *testing.T) {
	t.Parallel()
	if _, err := Convert([]byte("<html><body><p>unclosed"), Options{}); err != nil {
		t.Fatalf("lenient parsing failed: %v", err)
	}
}
