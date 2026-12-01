package site

import "testing"

func TestSubstackGolden(t *testing.T) {
	t.Parallel()
	doc := checkGolden(t, Substack{}, "substack", "https://janedoe.substack.com/p/why-markdown-wins")
	if doc.Title != "Why markdown wins" {
		t.Fatalf("title = %q", doc.Title)
	}
	if doc.Byline != "Jane Doe" {
		t.Fatalf("byline = %q", doc.Byline)
	}
}

func TestSubstackMissingPost(t *testing.T) {
	t.Parallel()
	if _, err := (Substack{}).Extract([]byte("<html><body></body></html>"), mustURL(t, "https://jane.substack.com/p/x")); err == nil {
		t.Fatal("page without a post accepted")
	}
}
