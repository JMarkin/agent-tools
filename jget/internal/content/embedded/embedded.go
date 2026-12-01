// Package embedded handles mining inline JSON and script blobs from a page.
package embedded

import (
	"bytes"

	"github.com/PuerkitoBio/goquery"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Provider names this rung in the document.
const Provider = "embedded"

// maxScript ignores oversized scripts: a multi-megabyte blob is not a payload.
const maxScript = 2 << 20

// markers are the substrings that hint at a payload worth mining.
var markers = []string{
	"application/ld+json",
	"__NEXT_DATA__",
	"__INITIAL_STATE__",
	"__APOLLO_STATE__",
	"__NUXT__",
}

// Extract mines the embedded payload of a page, in order of reliability:
// JSON-LD, then Next.js data, then a large inline JSON script blob.
func Extract(body []byte) (content.Document, error) {
	doc, ok := mine(body)
	if !ok {
		return content.Document{}, errs.New(errs.Unreadable, "no embedded payload")
	}
	doc.Classification = content.ClassContent
	doc.Provider = Provider
	return doc, nil
}

// Available reports whether the body looks like it carries a payload. It only
// scans for markers, so a false positive costs one Extract call.
func Available(body []byte) bool {
	for _, marker := range markers {
		if bytes.Contains(body, []byte(marker)) {
			return true
		}
	}
	return false
}

// mine runs the sources in order and returns the first document with content.
func mine(body []byte) (content.Document, bool) {
	sel, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return content.Document{}, false
	}
	sources := []func(*goquery.Document) content.Document{fromLDJSON, fromNextData, fromScriptBlob}
	for _, source := range sources {
		doc := source(sel)
		if doc.Markdown != "" || doc.Title != "" {
			return doc, true
		}
	}
	return content.Document{}, false
}

// fromLDJSON reads the schema.org article objects of a page.
func fromLDJSON(sel *goquery.Document) content.Document {
	for _, raw := range scriptTexts(sel, `script[type="application/ld+json"]`) {
		root, ok := decode(raw)
		if !ok {
			continue
		}
		if doc, ok := ldArticle(root); ok {
			return doc
		}
	}
	return content.Document{}
}

// ldArticle reads the first schema.org article object of a decoded document.
func ldArticle(root any) (content.Document, bool) {
	doc, body := content.Document{}, ""
	walkAny(root, func(m map[string]any) {
		if !isArticle(m) {
			return
		}
		if doc.Title == "" {
			doc.Title = firstString(m, "headline", "name")
		}
		if doc.Byline == "" {
			doc.Byline = authorName(m["author"])
		}
		if body == "" {
			body = firstString(m, "articleBody")
		}
	})
	if body == "" {
		return content.Document{}, false
	}
	doc.Markdown = render(doc.Title, body)
	return doc, true
}

// fromNextData reads the Next.js page props blob.
func fromNextData(sel *goquery.Document) content.Document {
	for _, raw := range scriptTexts(sel, "#__NEXT_DATA__") {
		if doc, ok := fromJSONText(raw); ok {
			return doc
		}
	}
	return content.Document{}
}

// fromScriptBlob mines a large inline JSON assignment, such as
// window.__INITIAL_STATE__ = {...}.
func fromScriptBlob(sel *goquery.Document) content.Document {
	for _, text := range scriptTexts(sel, "script") {
		if !blobLike(text) {
			continue
		}
		raw, ok := jsonBlob(text)
		if !ok {
			continue
		}
		if doc, ok := fromJSONText(raw); ok {
			return doc
		}
	}
	return content.Document{}
}

// scriptTexts returns the bodies of the matching scripts that are within the
// size guard.
func scriptTexts(sel *goquery.Document, query string) []string {
	found := sel.Find(query)
	out := make([]string, 0, found.Length())
	found.Each(func(_ int, s *goquery.Selection) {
		if text := s.Text(); text != "" && len(text) <= maxScript {
			out = append(out, text)
		}
	})
	return out
}
