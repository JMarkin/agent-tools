package archive

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// seed writes two versions for one URL and one for another.
func seed(t *testing.T) (store *Archive, first, second Entry) {
	t.Helper()
	root := t.TempDir()
	a := New(root)
	now := time.Date(2026, 11, 14, 21, 38, 0, 0, time.UTC)
	a.Now = func() time.Time { return now }
	derived, err := Derive(root, "https://example.com/docs", "anon")
	if err != nil {
		t.Fatal(err)
	}
	other, err := Derive(root, "https://example.com/other", "anon")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Append(derived, testMeta(derived.URL, now)); err != nil {
		t.Fatal(err)
	}
	a.Now = func() time.Time { return now.Add(time.Minute) }
	if _, err := a.Append(derived, testMeta(derived.URL, now.Add(time.Minute))); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Append(other, testMeta(other.URL, now)); err != nil {
		t.Fatal(err)
	}
	return a, derived, other
}

func TestWalkListsEntries(t *testing.T) {
	t.Parallel()
	a, first, _ := seed(t)
	seen := map[string]int{}
	if err := a.Walk(func(entry Entry, versions []Version) error {
		seen[entry.URL] = len(versions)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if seen[first.URL] != 2 {
		t.Fatalf("entry versions = %d, want 2 (%v)", seen[first.URL], seen)
	}
	if len(seen) != 2 {
		t.Fatalf("entries = %d, want 2", len(seen))
	}
}

func TestWalkSkipsDirectoriesWithoutVersions(t *testing.T) {
	t.Parallel()
	a, _, _ := seed(t)
	stray := filepath.Join(a.Root, "stray.example.com", "page__deadbeef")
	if err := os.MkdirAll(stray, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stray, urlFile), []byte("https://stray.example.com/page\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	count := 0
	if err := a.Walk(func(Entry, []Version) error { count++; return nil }); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("walk visited %d entries, want 2", count)
	}
}

func TestStats(t *testing.T) {
	t.Parallel()
	a, _, _ := seed(t)
	stats, err := a.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.Entries != 2 || stats.Versions != 3 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.Bytes == 0 {
		t.Fatal("byte total is zero")
	}
	if stats.Oldest == 0 || stats.Newest < stats.Oldest {
		t.Fatalf("time range = %+v", stats)
	}
}

func TestForgetOneURL(t *testing.T) {
	t.Parallel()
	a, first, second := seed(t)
	removed, err := a.Forget(first.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 {
		t.Fatalf("removed = %v", removed)
	}
	if _, err := os.Stat(first.Dir); !os.IsNotExist(err) {
		t.Fatal("forgotten entry still on disk")
	}
	if _, err := os.Stat(second.Dir); err != nil {
		t.Fatalf("unrelated entry was removed: %v", err)
	}
}

func TestForgetAll(t *testing.T) {
	t.Parallel()
	a, _, _ := seed(t)
	removed, err := a.ForgetAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 2 {
		t.Fatalf("removed = %v", removed)
	}
	stats, err := a.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.Entries != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestForgetNormalisesTheURL(t *testing.T) {
	t.Parallel()
	a, _, _ := seed(t)
	removed, err := a.Forget("HTTPS://Example.com/docs#fragment")
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 {
		t.Fatalf("removed = %v", removed)
	}
}

func TestTouchMovesValidationWithoutAVersion(t *testing.T) {
	t.Parallel()
	a, entry, _ := seed(t)
	versions, err := a.Versions(entry)
	if err != nil || len(versions) != 2 {
		t.Fatalf("versions = %d, err = %v", len(versions), err)
	}
	at := time.Date(2026, 11, 15, 9, 0, 0, 0, time.UTC)
	if err := a.Touch(entry, versions[1], at); err != nil {
		t.Fatal(err)
	}
	after, err := a.Versions(entry)
	if err != nil || len(after) != 2 {
		t.Fatalf("versions after touch = %d, err = %v", len(after), err)
	}
	if !after[1].Meta.ValidatedAt.Equal(at) {
		t.Fatalf("validated_at = %s", after[1].Meta.ValidatedAt)
	}
	if !after[0].Meta.ValidatedAt.Equal(versions[0].Meta.ValidatedAt) {
		t.Fatalf("touch moved another version: %s", after[0].Meta.ValidatedAt)
	}
	assertPayloads(t, a, entry, after[1].Name)
}

// assertPayloads checks that a version carries markdown and a raw body.
func assertPayloads(t *testing.T, a *Archive, entry Entry, name string) {
	t.Helper()
	markdown, err := a.Markdown(entry, name)
	if err != nil || len(markdown) == 0 {
		t.Fatalf("markdown = %q, err = %v", markdown, err)
	}
	raw, err := a.Raw(entry, name)
	if err != nil || len(raw) == 0 {
		t.Fatalf("raw body lost: %q, err = %v", raw, err)
	}
}
