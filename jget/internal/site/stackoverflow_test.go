package site

import "testing"

func TestStackOverflowGolden(t *testing.T) {
	t.Parallel()
	doc := checkGolden(t, StackOverflow{}, "stackoverflow", "https://stackoverflow.com/questions/1/how-do-i-extract-text")
	if doc.Title != "How do I extract text from HTML in Go?" {
		t.Fatalf("title = %q", doc.Title)
	}
}

func TestStackOverflowMissingBody(t *testing.T) {
	t.Parallel()
	body := []byte(`<html><body><div id="question-header"><h1>Only a title</h1></div></body></html>`)
	if _, err := (StackOverflow{}).Extract(body, mustURL(t, "https://stackoverflow.com/questions/1")); err == nil {
		t.Fatal("page without post bodies accepted")
	}
}
