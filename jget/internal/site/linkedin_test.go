package site

import "testing"

func TestLinkedInGolden(t *testing.T) {
	t.Parallel()
	doc := checkGolden(t, LinkedIn{}, "linkedin", "https://www.linkedin.com/in/janedoe")
	if doc.Title != "Jane Doe - Senior Go Engineer | LinkedIn" {
		t.Fatalf("title = %q", doc.Title)
	}
	if len(doc.Markdown) > 400 {
		t.Fatalf("markdown holds scraped page content: %q", doc.Markdown)
	}
}

func TestLinkedInWithoutMetadata(t *testing.T) {
	t.Parallel()
	body := []byte(`<html><body><div class="authwall">Sign in</div></body></html>`)
	if _, err := (LinkedIn{}).Extract(body, mustURL(t, "https://www.linkedin.com/in/janedoe")); err == nil {
		t.Fatal("page without metadata accepted")
	}
}
