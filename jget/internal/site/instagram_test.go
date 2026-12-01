package site

import (
	"strings"
	"testing"
)

func TestInstagramGolden(t *testing.T) {
	t.Parallel()
	doc := checkGolden(t, Instagram{}, "instagram", "https://www.instagram.com/p/Cabc123/")
	if doc.Title != "Jane Doe (@janedoe) • Instagram photo" {
		t.Fatalf("title = %q", doc.Title)
	}
	if strings.Contains(doc.Markdown, "<div") {
		t.Fatalf("markdown holds scraped page markup: %q", doc.Markdown)
	}
}

func TestInstagramWithoutMetadata(t *testing.T) {
	t.Parallel()
	if _, err := (Instagram{}).Extract([]byte(`<html><body></body></html>`), mustURL(t, "https://www.instagram.com/p/Cabc123/")); err == nil {
		t.Fatal("page without metadata accepted")
	}
}
