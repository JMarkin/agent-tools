package html

import (
	"strings"
	"testing"
)

// focusFixture is a page where only one section answers the question.
const focusFixture = `<html><body><article>
<h1>Garden tools</h1>
<p>The fork breaks up compacted soil and the spade moves it.</p>
<h2>Pricing tiers</h2>
<p>The starter tier costs nine dollars a month for three seats.</p>
<p>The team tier costs forty nine dollars a month for twenty five seats.</p>
<h2>Shipping</h2>
<p>Orders leave the warehouse within two days.</p>
</article></body></html>`

func TestFocusKeepsAnsweringBlocks(t *testing.T) {
	t.Parallel()
	doc, err := Convert([]byte(focusFixture), Options{Focus: "pricing tiers"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"starter tier", "team tier"} {
		if !strings.Contains(doc.Markdown, want) {
			t.Fatalf("answer lost (%q):\n%s", want, doc.Markdown)
		}
	}
	for _, unwanted := range []string{"compacted soil", "warehouse"} {
		if strings.Contains(doc.Markdown, unwanted) {
			t.Fatalf("unrelated block survived (%q):\n%s", unwanted, doc.Markdown)
		}
	}
}

func TestFocusWithoutMatchesKeepsThePage(t *testing.T) {
	t.Parallel()
	doc, err := Convert([]byte(focusFixture), Options{Focus: "quantum chromodynamics"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc.Markdown, "compacted soil") || !strings.Contains(doc.Markdown, "warehouse") {
		t.Fatalf("a failed focus dropped the content:\n%s", doc.Markdown)
	}
}

func TestFocusIgnoresShortTerms(t *testing.T) {
	t.Parallel()
	doc, err := Convert([]byte(focusFixture), Options{Focus: "of to"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc.Markdown, "compacted soil") {
		t.Fatalf("a query of stop words filtered the page:\n%s", doc.Markdown)
	}
}
