package site

import "testing"

func TestMastodonGolden(t *testing.T) {
	t.Parallel()
	doc := checkGolden(t, Mastodon{}, "mastodon", "https://example.social/@jane/113000000000000001")
	if doc.Title != "Jane Doe" {
		t.Fatalf("title = %q", doc.Title)
	}
	if doc.Byline != "@jane@example.social" {
		t.Fatalf("byline = %q", doc.Byline)
	}
}

func TestMastodonMissingStatus(t *testing.T) {
	t.Parallel()
	if _, err := (Mastodon{}).Extract([]byte("<html><body></body></html>"), mustURL(t, "https://example.social/@jane/1")); err == nil {
		t.Fatal("page without status content accepted")
	}
}
