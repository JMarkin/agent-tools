package htmlmd

import (
	"net/url"
	"strings"
	"testing"

	stdhtml "golang.org/x/net/html"
)

// bodyOf parses a fragment into a body element, the node shape both callers hand
// to ToMarkdown.
func bodyOf(t *testing.T, fragment string) *stdhtml.Node {
	t.Helper()
	doc, err := stdhtml.Parse(strings.NewReader("<!doctype html><html><body>" + fragment + "</body></html>"))
	if err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	for n := doc.FirstChild; n != nil; n = n.NextSibling {
		if n.Type != stdhtml.ElementNode || n.Data != "html" {
			continue
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == stdhtml.ElementNode && c.Data == "body" {
				return c
			}
		}
	}
	t.Fatal("fixture has no body element")
	return nil
}

// TestToMarkdown freezes the markdown both tools ship: the case classes below are
// the ones jget and jconf rely on.
func TestToMarkdown(t *testing.T) {
	t.Parallel()
	base, err := url.Parse("https://example.com/docs/page.html")
	if err != nil {
		t.Fatalf("parse base url: %v", err)
	}
	cases := []struct {
		name string
		html string
		base *url.URL
		want string
	}{
		{
			name: "headings",
			html: `<h1>Title</h1><h2>Sub</h2><h3>Third</h3>`,
			want: "# Title\n\n## Sub\n\n### Third",
		},
		{
			name: "paragraphs",
			html: `<p>one</p><p>two</p>`,
			want: "one\n\ntwo",
		},
		{
			name: "line break and emphasis",
			html: `<p>line one<br>line two <strong>bold</strong> and <em>ital</em></p>`,
			want: "line one\nline two **bold** and *ital*",
		},
		{
			name: "blockquote",
			html: `<blockquote><p>first</p><p>second</p></blockquote>`,
			want: "> first\n>\n> second",
		},
		{
			name: "unordered list",
			html: `<ul><li>alpha</li><li>beta</li></ul>`,
			want: "- alpha\n- beta",
		},
		{
			name: "ordered list",
			html: `<ol><li>first</li><li>second</li></ol>`,
			want: "1. first\n2. second",
		},
		{
			name: "nested list",
			html: `<ul><li>alpha<ul><li>nested</li></ul></li><li>beta</li></ul>`,
			want: "- alpha\n\n  - nested\n- beta",
		},
		{
			name: "list item with inline code",
			html: `<ul><li>run <code>make build</code></li></ul>`,
			want: "- run `make build`",
		},
		{
			name: "relative link without a base",
			html: `<p>see <a href="/x/y">the docs</a></p>`,
			want: "see [the docs](/x/y)",
		},
		{
			// Only the origin of base travels: callers absolutise paths themselves.
			name: "relative link resolved against the base origin",
			html: `<p>see <a href="other.html">the docs</a></p>`,
			base: base,
			want: "see [the docs](https://example.com/other.html)",
		},
		{
			name: "absolute link kept as written",
			html: `<p>see <a href="https://other.test/a?b=1#c">the docs</a></p>`,
			base: base,
			want: "see [the docs](https://other.test/a?b=1#c)",
		},
		{
			name: "textless link dropped",
			html: `<p><a href="/gone"></a></p><p>after</p>`,
			want: "after",
		},
		{
			name: "image alt and source",
			html: `<p><img src="/i.png" alt="pic"></p>`,
			want: "![pic](/i.png)",
		},
		{
			name: "image source resolved against the base origin",
			html: `<p><img src="/i.png" alt="pic"></p>`,
			base: base,
			want: "![pic](https://example.com/i.png)",
		},
		{
			name: "inline code",
			html: `<p>run <code>go test ./...</code> now</p>`,
			want: "run `go test ./...` now",
		},
		{
			name: "fenced code with language",
			html: "<pre><code class=\"language-go\">\n\nfunc main() {}\n\n</code></pre>",
			want: "```go\n\nfunc main() {}\n\n```",
		},
		{
			name: "fenced code without language keeps whitespace",
			html: "<pre>plain block\n  indented\n</pre>",
			want: "```\nplain block\n  indented\n```",
		},
		{
			name: "table",
			html: `<table><tr><th>Name</th><th>Value</th></tr><tr><td>a</td><td>1</td></tr><tr><td>b</td><td>2</td></tr></table>`,
			want: "| Name | Value |\n|------|-------|\n| a    | 1     |\n| b    | 2     |",
		},
		{
			name: "table cell entity",
			html: `<table><tr><th>h&nbsp;1</th></tr><tr><td>v&nbsp;1</td></tr></table>`,
			want: "| h\u00a01 |\n|-----|\n| v\u00a01 |",
		},
		{
			name: "collapsed whitespace",
			html: "<p>  one\n   two\tthree  </p>\n\n\n<p>next</p>",
			want: "one two three\n\nnext",
		},
		{
			name: "entities",
			html: `<p>a &amp; b &lt;tag&gt; &#65;&#x42; &copy;&nbsp;x</p>`,
			want: "a & b &lt;tag&gt; AB ©\u00a0x",
		},
		{
			name: "stray closing tag",
			html: `<p>text</div></span></p>`,
			want: "text",
		},
		{
			name: "unclosed paragraph",
			html: `<p>first<p>second`,
			want: "first\n\nsecond",
		},
		{
			name: "bare list item",
			html: `<li>loose item</li>`,
			want: "loose item",
		},
		{
			name: "empty paragraph",
			html: `<p></p><p>x</p>`,
			want: "x",
		},
		{
			name: "plain text without markup",
			html: `just text`,
			want: "just text",
		},
		{
			name: "empty fragment",
			html: ``,
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := ToMarkdown(bodyOf(t, tc.html), tc.base)
			if err != nil {
				t.Fatalf("ToMarkdown(%s) error: %v", tc.name, err)
			}
			if got != tc.want {
				t.Fatalf("ToMarkdown(%s) =\n%q\nwant\n%q", tc.name, got, tc.want)
			}
		})
	}
}

// TestTidy pins the cleanup every caller gets after conversion.
func TestTidy(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"blank line runs squeezed", "a\n\n\n\nb", "a\n\nb"},
		{"leading and trailing blanks trimmed", "\n\n\na\n\n\n", "a"},
		{"trailing whitespace trimmed", "a  \nb\t\n", "a\nb"},
		{"carriage returns normalised", "a\r\n\r\n\r\nb", "a\n\nb"},
		{"textless links only", "[](/x)\n[](/y)", ""},
		{"textless link removed from a block", "\n[](/x)  \n\na", "a"},
		{"textless link with text kept", "[](/x) text", "[](/x) text"},
		{"labeled link kept", "[t](/x)\n", "[t](/x)"},
		{"whitespace only", "\n \n\t\n", ""},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := Tidy(tc.in); got != tc.want {
				t.Fatalf("Tidy(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
