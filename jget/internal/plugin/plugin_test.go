package plugin

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sampleConfig = `
[[extractor]]
name = "my-wiki"
match = '^https://wiki\.example\.com/'
type = "css"
content = "article.markdown-body"
title = "h1"
strip = ["nav", "footer"]

[[extractor]]
name = "legacy"
match = "^https://legacy.example.com/"
type = "binary"
command = "my-extractor"
`

// writeConfig stores a plugins.toml in a temporary directory.
func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "plugins.toml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// mustURL parses a test URL or stops the test.
func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return u
}

func TestLoad(t *testing.T) {
	found, err := Load(writeConfig(t, sampleConfig))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(found) != 2 {
		t.Fatalf("extractors = %d, want 2", len(found))
	}
	css := found[0]
	if css.Name != "my-wiki" || css.Type != TypeCSS || css.Content != "article.markdown-body" || css.Title != "h1" {
		t.Fatalf("css extractor = %+v", css)
	}
	if len(css.Strip) != 2 || css.Strip[0] != "nav" {
		t.Fatalf("strip = %v", css.Strip)
	}
	if found[1].Command != "my-extractor" {
		t.Fatalf("command = %q", found[1].Command)
	}
}

func TestLoadErrors(t *testing.T) {
	cases := map[string]string{
		"missing name":       "[[extractor]]\nmatch = \"a\"\ntype = \"css\"\ncontent = \"p\"\n",
		"invalid match":      "[[extractor]]\nname = \"x\"\nmatch = \"(\"\ntype = \"css\"\ncontent = \"p\"\n",
		"unknown type":       "[[extractor]]\nname = \"x\"\nmatch = \"a\"\ntype = \"regex\"\n",
		"css without body":   "[[extractor]]\nname = \"x\"\nmatch = \"a\"\ntype = \"css\"\n",
		"binary without cli": "[[extractor]]\nname = \"x\"\nmatch = \"a\"\ntype = \"binary\"\n",
		"malformed toml":     "[[extractor]\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(writeConfig(t, content)); err == nil {
				t.Fatal("invalid config accepted")
			}
		})
	}
	if _, err := Load(filepath.Join(t.TempDir(), "absent.toml")); err == nil {
		t.Fatal("missing file accepted")
	}
}

func TestMatches(t *testing.T) {
	ex := Extractor{Match: `^https://wiki\.example\.com/`}
	if !ex.Matches(mustURL(t, "https://wiki.example.com/page")) {
		t.Fatal("matching URL rejected")
	}
	if ex.Matches(mustURL(t, "https://example.com/page")) {
		t.Fatal("other URL accepted")
	}
	broken := Extractor{Match: "("}
	if broken.Matches(mustURL(t, "https://wiki.example.com/page")) {
		t.Fatal("invalid regexp accepted")
	}
}

func TestCSSDocument(t *testing.T) {
	body := []byte(`<html><head><title>Docs</title></head><body>
<nav>navigation</nav>
<h1>Install</h1>
<article class="markdown-body"><p>Run the install command.</p></article>
</body></html>`)
	ex := Extractor{Name: "my-wiki", Type: TypeCSS, Content: "article.markdown-body", Title: "h1", Strip: []string{"nav"}}
	doc, err := NewDocument(ex, mustURL(t, "https://wiki.example.com/page"), body)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if doc.Title != "Install" {
		t.Fatalf("title = %q", doc.Title)
	}
	if doc.Markdown != "Run the install command." {
		t.Fatalf("markdown = %q", doc.Markdown)
	}
	if doc.Provider != "my-wiki" {
		t.Fatalf("provider = %q", doc.Provider)
	}
}

func TestCSSDocumentErrors(t *testing.T) {
	body := []byte(`<html><body><p>Nothing here.</p></body></html>`)
	if _, err := NewDocument(Extractor{Name: "x", Type: TypeCSS, Content: "article"}, nil, body); err == nil {
		t.Fatal("empty selection accepted")
	}
	ex := Extractor{Name: "x", Type: TypeCSS, Content: "p", Title: "h1"}
	doc, err := NewDocument(ex, mustURL(t, "https://example.com/"), body)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if doc.Markdown != "Nothing here." {
		t.Fatalf("markdown = %q", doc.Markdown)
	}
}

func TestBinaryDocument(t *testing.T) {
	ex := Extractor{
		Name:    "legacy",
		Type:    TypeBinary,
		Command: `printf '{"title":"%s","markdown":"got %s"}' "$(cat)" "$(cat /dev/fd/3)"`,
	}
	doc, err := NewDocument(ex, mustURL(t, "https://legacy.example.com/post"), []byte("page body"))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if doc.Markdown != "got page body" {
		t.Fatalf("markdown = %q", doc.Markdown)
	}
	if !strings.Contains(doc.Title, "https://legacy.example.com/post") {
		t.Fatalf("stdin did not carry the URL: title = %q", doc.Title)
	}
	if doc.Provider != "legacy" {
		t.Fatalf("provider = %q", doc.Provider)
	}
}

func TestBinaryDocumentScriptFile(t *testing.T) {
	script := filepath.Join(t.TempDir(), "extract.sh")
	content := "#!/bin/sh\ncat >/dev/null\nprintf '{\"title\":\"script\",\"markdown\":\"from script\"}'\n"
	if err := os.WriteFile(script, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	ex := Extractor{Name: "script", Type: TypeBinary, Command: "sh " + script}
	doc, err := NewDocument(ex, mustURL(t, "https://legacy.example.com/post"), []byte("page body"))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if doc.Markdown != "from script" {
		t.Fatalf("markdown = %q", doc.Markdown)
	}
}

func TestBinaryDocumentFailures(t *testing.T) {
	cases := map[string]string{
		"non-zero exit": "echo boom >&2; exit 3",
		"invalid json":  `printf 'not json'`,
		"empty result":  `printf '{}'`,
	}
	for name, command := range cases {
		t.Run(name, func(t *testing.T) {
			ex := Extractor{Name: "legacy", Type: TypeBinary, Command: command}
			if _, err := NewDocument(ex, mustURL(t, "https://legacy.example.com/"), nil); err == nil {
				t.Fatal("failing extractor accepted")
			}
		})
	}
}

func TestBinaryDocumentTimeout(t *testing.T) {
	previous := Timeout
	Timeout = 100 * time.Millisecond
	defer func() { Timeout = previous }()
	ex := Extractor{Name: "slow", Type: TypeBinary, Command: "sleep 5"}
	start := time.Now()
	_, err := NewDocument(ex, mustURL(t, "https://legacy.example.com/"), nil)
	if err == nil {
		t.Fatal("timed out extractor accepted")
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("timeout not enforced, took %s", elapsed)
	}
}

func TestNewDocumentUnknownType(t *testing.T) {
	if _, err := NewDocument(Extractor{Name: "x", Type: "regex"}, mustURL(t, "https://example.com/"), nil); err == nil {
		t.Fatal("unknown type accepted")
	}
}
