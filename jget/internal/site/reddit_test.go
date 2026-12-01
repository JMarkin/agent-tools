package site

import "testing"

func TestRedditGolden(t *testing.T) {
	t.Parallel()
	doc := checkGolden(t, Reddit{}, "reddit", "https://www.reddit.com/r/golang/comments/1abc/readability_beats_scraping/")
	if doc.Title != "Readability beats scraping" {
		t.Fatalf("title = %q", doc.Title)
	}
	if doc.Byline != "devtools" {
		t.Fatalf("byline = %q", doc.Byline)
	}
}

func TestRedditLegacyPost(t *testing.T) {
	t.Parallel()
	body := []byte(`<html><body>
<div class="post">
  <p class="title"><a class="title" href="/r/golang/comments/9">Readability beats scraping</a></p>
  <div class="usertext-body"><div class="md"><p>I benchmarked five extractors.</p></div></div>
</div>
</body></html>`)
	doc, err := Reddit{}.Extract(body, mustURL(t, "https://old.reddit.com/r/golang/comments/9"))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if doc.Title != "Readability beats scraping" {
		t.Fatalf("title = %q", doc.Title)
	}
	if doc.Markdown != "I benchmarked five extractors." {
		t.Fatalf("markdown = %q", doc.Markdown)
	}
}

func TestRedditEmptyPage(t *testing.T) {
	t.Parallel()
	if _, err := (Reddit{}).Extract([]byte("<html><body></body></html>"), mustURL(t, "https://reddit.com/")); err == nil {
		t.Fatal("empty page accepted")
	}
}
