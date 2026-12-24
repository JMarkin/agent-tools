package archive

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
)

func TestNormalizeURL(t *testing.T) {
	t.Parallel()
	cases := []struct{ in, want string }{
		{"HTTPS://Example.COM/Path?b=2&a=1#frag", "https://example.com/Path?a=1&b=2"},
		{"http://example.com:80/", "http://example.com/"},
		{"https://example.com:443/x", "https://example.com/x"},
		{"https://example.com", "https://example.com/"},
		{"https://example.com:8443/x", "https://example.com:8443/x"},
	}
	for _, tc := range cases {
		got, err := NormalizeURL(tc.in)
		if err != nil {
			t.Fatalf("%s: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("NormalizeURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestNormalizeRejectsBadInput(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"ftp://example.com/x", "https://", "://"} {
		if _, err := NormalizeURL(raw); err == nil {
			t.Fatalf("%q accepted", raw)
		}
	}
}

func TestDerivePathShape(t *testing.T) {
	t.Parallel()
	root := "/archive"
	entry, err := Derive(root, "https://example.com/docs/guide?q=1&a=2", "anon")
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(root, entry.Dir)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) != 4 {
		t.Fatalf("path %q has %d parts, want host/docs/guide/<slug>__<key%d>", rel, len(parts), keySuffix)
	}
	if parts[0] != "example.com" || parts[1] != "docs" || parts[2] != "guide" {
		t.Fatalf("unexpected segments: %v", parts)
	}
	checkLeaf(t, parts[3], "guide")
	if strings.Contains(rel, "q=1") || strings.Contains(rel, "anon") {
		t.Fatalf("query or credentials leaked into the directory: %v", rel)
	}
}

// checkLeaf asserts the leaf names the slug and carries a keySuffix-wide key.
func checkLeaf(t *testing.T, leaf, slug string) {
	t.Helper()
	if !strings.HasPrefix(leaf, slug+"__") {
		t.Fatalf("leaf %q does not start with the slug", leaf)
	}
	if len(leaf) != len(slug)+len("__")+keySuffix {
		t.Fatalf("leaf %q does not carry a %d-character key", leaf, keySuffix)
	}
}

func TestDeriveSeparatesURLsThatShareASlug(t *testing.T) {
	t.Parallel()
	first, err := Derive("/archive", "https://example.com/docs/guide?q=1", "anon")
	if err != nil {
		t.Fatal(err)
	}
	second, err := Derive("/archive", "https://example.com/docs/guide?q=2", "anon")
	if err != nil {
		t.Fatal(err)
	}
	if first.Dir == second.Dir {
		t.Fatalf("two URLs share a directory: %q", first.Dir)
	}
	if filepath.Dir(first.Dir) != filepath.Dir(second.Dir) {
		t.Fatalf("the pair differs outside the leaf: %q vs %q", first.Dir, second.Dir)
	}
}

func TestDeriveRootPathUsesIndex(t *testing.T) {
	t.Parallel()
	entry, err := Derive("/archive", "https://example.com/", "anon")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(entry.Dir, "index__") {
		t.Fatalf("dir = %q, want an index leaf", entry.Dir)
	}
}

func TestDeriveIsStableAndCredentialScoped(t *testing.T) {
	t.Parallel()
	first, _ := Derive("/archive", "https://example.com/a", "")
	second, _ := Derive("/archive", "https://example.com/a", "anon")
	if first.Dir != second.Dir {
		t.Fatalf("an empty fingerprint is not the anonymous one: %q vs %q", first.Dir, second.Dir)
	}
	third, _ := Derive("/archive", "https://example.com/a", "abc123")
	if third.Dir == first.Dir {
		t.Fatal("two credential sets share a directory")
	}
	other, _ := Derive("/archive", "https://example.com/b", "anon")
	if other.Dir == first.Dir {
		t.Fatal("two URLs share a directory")
	}
}

func TestDeriveLongSegmentsAndDepth(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("A", 120)
	deep := "https://example.com/" + strings.Join([]string{"a", "b", "c", "d", "e", "f", "g", "h"}, "/")
	entry, err := Derive("/archive", deep+"/"+long+"?x=1", "anon")
	if err != nil {
		t.Fatal(err)
	}
	rel, _ := filepath.Rel("/archive", entry.Dir)
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if len(part) > maxSegment+len("__")+keySuffix {
			t.Fatalf("segment %q is too long", part)
		}
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) > maxDepth+2 {
		t.Fatalf("path %q has %d levels", rel, len(parts))
	}
	if strings.Contains(rel, "A") {
		t.Fatalf("uppercase survived sanitizing: %q", rel)
	}
}

func TestDeriveEmptySegmentsBecomePlaceholders(t *testing.T) {
	t.Parallel()
	entry, err := Derive("/archive", "https://example.com/a%2F%2Fb/---", "anon")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(entry.Dir, "--") {
		t.Fatalf("sanitizing produced an empty-looking segment: %q", entry.Dir)
	}
}

func testMeta(url string, at time.Time) Fetch {
	return Fetch{
		Meta: Meta{
			Schema:         1,
			URL:            url,
			FinalURL:       url,
			FetchedAt:      at,
			ValidatedAt:    at,
			Status:         200,
			ContentType:    "text/html",
			ResolvedMode:   output.ModeStatic,
			Provider:       "generic",
			Classification: "content",
			QualityRank:    2,
			Credentials:    "anon",
			Guard:          output.GuardReport{Ingest: []output.Finding{}, Yara: []output.Finding{}},
			Warnings:       []string{},
		},
		Markdown: []byte("# Title\n\nbody\n"),
		Raw:      []byte("<html>body</html>"),
	}
}

func TestAppendWritesFilesAndMetaLast(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	a := New(root)
	at := time.Date(2026, 11, 14, 21, 38, 0, 123_000_000, time.UTC)
	a.Now = func() time.Time { return at }
	entry, err := Derive(root, "https://example.com/docs", "anon")
	if err != nil {
		t.Fatal(err)
	}
	f := testMeta(entry.URL, at)
	f.Meta.MarkdownBytes = len(f.Markdown)
	v, err := a.Append(entry, f)
	if err != nil {
		t.Fatal(err)
	}
	if v.Name != "20261114T213800.123Z" {
		t.Fatalf("version name = %q", v.Name)
	}
	assertVersionFiles(t, entry.Dir, v.Name)
	versions, err := a.Versions(entry)
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 1 || versions[0].Meta.URL != entry.URL {
		t.Fatalf("versions = %+v", versions)
	}
	md, err := a.Markdown(entry, v.Name)
	if err != nil || !bytes.Equal(md, f.Markdown) {
		t.Fatalf("markdown = %q, err = %v", md, err)
	}
}

// assertVersionFiles checks the three files a version must carry.
func assertVersionFiles(t *testing.T, entryDir, name string) {
	t.Helper()
	for _, suffix := range []string{".md", ".body.zst", ".json"} {
		if _, err := os.Stat(filepath.Join(entryDir, "v", name+suffix)); err != nil {
			t.Fatalf("missing %s file: %v", suffix, err)
		}
	}
}

func TestAppendSameMillisecondGetsSuffix(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	a := New(root)
	at := time.Date(2026, 11, 14, 21, 38, 0, 0, time.UTC)
	a.Now = func() time.Time { return at }
	entry, err := Derive(root, "https://example.com/x", "anon")
	if err != nil {
		t.Fatal(err)
	}
	first, err := a.Append(entry, testMeta(entry.URL, at))
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.Append(entry, testMeta(entry.URL, at))
	if err != nil {
		t.Fatal(err)
	}
	if first.Name == second.Name {
		t.Fatalf("two writes share the name %q", first.Name)
	}
	if second.Name != first.Name+"-1" {
		t.Fatalf("second name = %q, want a -1 suffix", second.Name)
	}
	versions, _ := a.Versions(entry)
	if len(versions) != 2 {
		t.Fatalf("versions = %d, want 2", len(versions))
	}
}

func TestVersionsSkipHalfWrittenEntries(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	a := New(root)
	at := time.Date(2026, 11, 14, 21, 38, 0, 0, time.UTC)
	entry, err := Derive(root, "https://example.com/y", "anon")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Append(entry, testMeta(entry.URL, at)); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(entry.Dir, "v")
	if err := os.WriteFile(filepath.Join(dir, "20261114T220000.000Z.md"), []byte("orphan"), 0o600); err != nil {
		t.Fatal(err)
	}
	versions, err := a.Versions(entry)
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 1 {
		t.Fatalf("versions = %d, want the orphan skipped", len(versions))
	}
}

func TestVersionsOnMissingEntry(t *testing.T) {
	t.Parallel()
	a := New(t.TempDir())
	versions, err := a.Versions(Entry{Dir: filepath.Join(a.Root, "absent")})
	if err != nil {
		t.Fatalf("a missing entry must not fail: %v", err)
	}
	if len(versions) != 0 {
		t.Fatalf("versions = %d", len(versions))
	}
}

func TestSelectionStampRoundTrip(t *testing.T) {
	a := New(t.TempDir())
	entry, err := Derive(a.Root, "https://example.com/a", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.Append(entry, Fetch{Meta: Meta{URL: entry.URL, FetchedAt: time.Now(), SelectionProof: "proof"}, Markdown: []byte("text")})
	if err != nil {
		t.Fatal(err)
	}
	versions, err := a.Versions(entry)
	if err != nil || len(versions) != 1 || versions[0].Meta.SelectionProof != "proof" {
		t.Fatal("lost proof", err)
	}
}
