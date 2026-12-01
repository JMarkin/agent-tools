package site

import (
	"embed"
	"flag"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
)

// update rewrites the golden files: go test ./internal/site -update
var update = flag.Bool("update", false, "update golden files")

//go:embed testdata/*.html
var fixtures embed.FS

// goldenProvider offers both halves checkGolden needs: a name and a body that
// comes from the fixture page itself.
type goldenProvider interface {
	Provider
	Extractor
}

// checkGolden runs one provider over its fixture and compares the markdown with
// the golden file.
func checkGolden(t *testing.T, p goldenProvider, fixture, rawURL string) content.Document {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse %q: %v", rawURL, err)
	}
	body, err := fixtures.ReadFile(filepath.Join("testdata", fixture+".html"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := p.Extract(body, u)
	if err != nil {
		t.Fatalf("%s extract: %v", p.Name(), err)
	}
	if doc.Provider != p.Name() {
		t.Fatalf("provider = %q, want %q", doc.Provider, p.Name())
	}
	path := filepath.Join("testdata", fixture+".golden.md")
	if *update {
		if err := os.WriteFile(path, []byte(doc.Markdown+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing golden file, run with -update: %v", err)
	}
	if got := doc.Markdown + "\n"; got != string(want) {
		t.Fatalf("markdown differs from %s:\n--- got ---\n%s\n--- want ---\n%s", path, got, want)
	}
	return doc
}
