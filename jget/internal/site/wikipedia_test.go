package site

import "testing"

func TestWikipediaGolden(t *testing.T) {
	t.Parallel()
	doc := checkGolden(t, Wikipedia{}, "wikipedia", "https://en.wikipedia.org/wiki/Markdown")
	if doc.Title != "Markdown" {
		t.Fatalf("title = %q", doc.Title)
	}
}

func TestWikipediaMissingBody(t *testing.T) {
	t.Parallel()
	if _, err := (Wikipedia{}).Extract([]byte("<html><body></body></html>"), mustURL(t, "https://en.wikipedia.org/wiki/Markdown")); err == nil {
		t.Fatal("page without an article body accepted")
	}
}
