package md

import (
	"flag"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// update rewrites the golden files: go test ./internal/content/md -update
var update = flag.Bool("update", false, "rewrite the golden files")

// fixtureBase is the page every fixture is converted against.
const fixtureBase = "https://example.com/blog/post"

// TestGolden converts every testdata fixture and compares it with its golden file.
// The corpus is copied from jget, but article, boilerplate, decorations, docs, forum
// and listing carry page chrome their jget goldens dropped, so they were regenerated.
func TestGolden(t *testing.T) {
	t.Parallel()
	base, err := url.Parse(fixtureBase)
	if err != nil {
		t.Fatal(err)
	}
	paths, err := filepath.Glob(filepath.Join("testdata", "*.html"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no fixtures in testdata")
	}
	for _, path := range paths {
		t.Run(strings.TrimSuffix(filepath.Base(path), ".html"), func(t *testing.T) {
			t.Parallel()
			checkGolden(t, path, base)
		})
	}
}

// checkGolden converts one fixture and compares it with its golden file.
func checkGolden(t *testing.T, path string, base *url.URL) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	res, err := ConvertStorage(body, Options{BaseURL: base})
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	goldenPath := strings.TrimSuffix(path, ".html") + ".golden.md"
	if *update {
		if err := os.WriteFile(goldenPath, []byte(res.Markdown+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("missing golden file, run with -update: %v", err)
	}
	if got := res.Markdown + "\n"; got != string(want) {
		t.Fatalf("markdown differs from %s:\n--- got ---\n%s\n--- want ---\n%s", goldenPath, got, want)
	}
}

// TestDroppedStorageElements checks that storage-only elements are reported, not lost silently.
func TestDroppedStorageElements(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join("testdata", "storage-macro.html"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := ConvertStorage(body, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Dropped) == 0 {
		t.Fatalf("no dropped elements reported:\n%s", res.Markdown)
	}
	for _, want := range []string{"ac:structured-macro", "ri:page"} {
		if !slices.Contains(res.Dropped, want) {
			t.Fatalf("dropped %v does not contain %q", res.Dropped, want)
		}
	}
}

// TestDroppedOnLayout checks the layout and task-list fixture is counted the same way.
func TestDroppedOnLayout(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join("testdata", "storage-layout.html"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := ConvertStorage(body, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ac:layout", "ac:task", "ac:task-list"} {
		if !slices.Contains(res.Dropped, want) {
			t.Fatalf("dropped %v does not contain %q", res.Dropped, want)
		}
	}
}

// TestFixtureCorpus pins the copied corpus: a missing pair means SC-009 lost its coverage, and an
// unlisted fixture means a new one arrived without a golden file.
func TestFixtureCorpus(t *testing.T) {
	t.Parallel()
	want := []string{
		"article", "attributes", "boilerplate", "code-macro", "decorations", "docs", "forum", "gallery",
		"illustration", "javascript", "listing", "minimal", "nested", "storage-layout",
		"storage-macro", "table", "unicode",
	}
	for _, name := range want {
		for _, ext := range []string{".html", ".golden.md"} {
			if _, err := os.Stat(filepath.Join("testdata", name+ext)); err != nil {
				t.Fatalf("fixture pair %s%s: %v", name, ext, err)
			}
		}
	}
	paths, err := filepath.Glob(filepath.Join("testdata", "*.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), ".html")
		if !slices.Contains(want, name) {
			t.Fatalf("fixture %s is not in the pinned corpus; add its golden file and its name", name)
		}
	}
}
