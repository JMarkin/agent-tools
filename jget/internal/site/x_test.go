package site

import "testing"

func TestXGolden(t *testing.T) {
	t.Parallel()
	doc := checkGolden(t, X{}, "x", "https://x.com/janedoe/status/1790000000000000000")
	if doc.Title != "Jane Doe on X" {
		t.Fatalf("title = %q", doc.Title)
	}
	if doc.Byline != "Jane Doe" {
		t.Fatalf("byline = %q", doc.Byline)
	}
}

func TestXMetaFallback(t *testing.T) {
	t.Parallel()
	body := []byte(`<html><head>
<meta property="og:title" content="Jane Doe on X">
<meta property="og:description" content="Shipping the fetch pipeline today.">
</head><body><div id="react-root"></div></body></html>`)
	u := mustURL(t, "https://twitter.com/janedoe/status/1")
	doc, err := X{}.Extract(body, u)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if doc.Markdown != "Shipping the fetch pipeline today." {
		t.Fatalf("markdown = %q", doc.Markdown)
	}
}

func TestXNoTweet(t *testing.T) {
	t.Parallel()
	body := []byte(`<html><head><title>X</title></head><body></body></html>`)
	if _, err := (X{}).Extract(body, mustURL(t, "https://x.com/janedoe")); err == nil {
		t.Fatal("empty page accepted")
	}
}
