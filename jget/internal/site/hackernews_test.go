package site

import "testing"

func TestHackerNewsGolden(t *testing.T) {
	t.Parallel()
	doc := checkGolden(t, HackerNews{}, "hackernews", "https://news.ycombinator.com/item?id=40000001")
	if doc.Title != "Show HN: jget – fetch a page as markdown" {
		t.Fatalf("title = %q", doc.Title)
	}
}

func TestHackerNewsWithoutComments(t *testing.T) {
	t.Parallel()
	body := []byte(`<html><body><span class="titleline"><a href="https://jget.dev">Show HN: jget</a></span></body></html>`)
	doc, err := HackerNews{}.Extract(body, mustURL(t, "https://news.ycombinator.com/item?id=1"))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if doc.Markdown != "" {
		t.Fatalf("markdown = %q, want empty", doc.Markdown)
	}
}
