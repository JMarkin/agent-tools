package html

import (
	"strings"
	"unicode"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
)

// blockSelectors are the elements focus filtering considers.
var blockSelectors = []string{"p", "li", "pre", "blockquote", "td", "h2", "h3", "h4", "h5", "h6"}

// applyFocus keeps the blocks that answer the query and drops the rest. When
// nothing matches, the page is left alone: a focus that hides everything is
// worse than the full body.
func applyFocus(root *goquery.Selection, query string) {
	terms := termsOf(query)
	if len(terms) == 0 || root.Length() == 0 {
		return
	}
	blocks := root.Find(strings.Join(blockSelectors, ", "))
	kept := make(map[*html.Node]bool)
	blocks.Each(func(_ int, block *goquery.Selection) {
		if matchesAny(block.Text(), terms) {
			kept[block.Get(0)] = true
		}
	})
	if len(kept) == 0 {
		return
	}
	// Nested blocks are not expected here; a removed parent takes its children.
	blocks.Each(func(_ int, block *goquery.Selection) {
		if !kept[block.Get(0)] {
			block.Remove()
		}
	})
}

// termsOf splits a query into lowercase terms of more than two characters.
func termsOf(query string) []string {
	fields := strings.Fields(strings.ToLower(query))
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		if len(field) > 2 {
			out = append(out, field)
		}
	}
	return out
}

// matchesAny reports whether any word of text matches a term. A shared prefix
// bridges simple plurals and inflections.
func matchesAny(text string, terms []string) bool {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for _, term := range terms {
		for _, word := range words {
			if strings.HasPrefix(word, term) || strings.HasPrefix(term, word) {
				return true
			}
		}
	}
	return false
}
