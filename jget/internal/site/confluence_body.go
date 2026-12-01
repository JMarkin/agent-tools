package site

import (
	"html"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

// confluenceStrip is dropped from every Confluence body: headings already carry
// the structure a table of contents repeats, and the title is the document title
// rather than the first line of the body.
var confluenceStrip = []string{"div.toc-macro", "ul.toc", "div.table-of-contents", "#title-heading"}

// infoLabels are the default labels of the information macros, used when the
// macro carries no title of its own.
var infoLabels = map[string]string{"note": "Note", "info": "Info", "tip": "Tip", "warning": "Warning"}

// confluenceMarkdown rewrites the macros of one rendered body into plain HTML and
// converts it with the shared extractor, so both body paths produce one shape.
func confluenceMarkdown(markup string, base *url.URL) (string, error) {
	doc, err := parse([]byte("<html><body>" + markup + "</body></html>"))
	if err != nil {
		return "", err
	}
	body := doc.Find("body").First()
	normaliseMacros(body)
	return convert(body, base, confluenceStrip...)
}

// normaliseMacros rewrites every macro family the converter has no rule for. A
// family that does not match here degrades to its visible text, never to an
// error, so a wrong selector costs fidelity only.
func normaliseMacros(root *goquery.Selection) {
	rewriteCode(root)
	rewriteInfo(root)
	rewritePanels(root)
	rewriteExpands(root)
	rewriteChildren(root)
	dropCreateLinks(root)
	unwrapMacros(root)
}

// rewriteCode turns the code macros into the pre/code pair the converter fences
// with the declared language.
func rewriteCode(root *goquery.Selection) {
	root.Find("div.code, div.code-panel").Each(func(_ int, s *goquery.Selection) {
		pre := s.Find("pre").First()
		if pre.Length() == 0 {
			return
		}
		s.ReplaceWithHtml(codeBlock(pre.Text(), codeLanguage(pre)))
	})
	// a highlighted pre outside a code panel is its own macro
	root.Find("pre.syntaxhighlighter-pre").Each(func(_ int, s *goquery.Selection) {
		s.ReplaceWithHtml(codeBlock(s.Text(), codeLanguage(s)))
	})
}

// codeBlock renders one source block as the markup the converter fences.
func codeBlock(source, language string) string {
	class := ""
	if language != "" {
		class = ` class="language-` + language + `"`
	}
	return "<pre><code" + class + ">" + html.EscapeString(strings.TrimRight(source, "\n")) + "</code></pre>"
}

// codeLanguage reads the declared language of a code macro: the SyntaxHighlighter
// brush, else a language-* class, else none.
func codeLanguage(pre *goquery.Selection) string {
	if params, ok := pre.Attr("data-syntaxhighlighter-params"); ok {
		if brush := brushName(params); brush != "" {
			return brush
		}
	}
	class, _ := pre.Attr("class")
	for _, token := range strings.Fields(class) {
		if language, ok := strings.CutPrefix(token, "language-"); ok {
			return languageToken(language)
		}
	}
	return ""
}

// brushName is the language a SyntaxHighlighter parameter string declares
// ("brush: java; gutter: false").
func brushName(params string) string {
	for _, part := range strings.Split(params, ";") {
		key, value, ok := strings.Cut(part, ":")
		if ok && strings.TrimSpace(key) == "brush" {
			return languageToken(value)
		}
	}
	return ""
}

// languageToken keeps what a fence tag may carry and drops the rest.
func languageToken(raw string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		case r == '+', r == '-', r == '#', r == '.', r == '_':
			return r
		}
		return -1
	}, raw))
}

// rewriteInfo turns the note, info, tip and warning macros into labeled quotes.
func rewriteInfo(root *goquery.Selection) {
	for kind, label := range infoLabels {
		root.Find("div.confluence-information-macro.confluence-information-macro-" + kind).
			Each(func(_ int, s *goquery.Selection) {
				title := text(s, ".confluence-information-macro-title")
				if title == "" {
					title = label
				}
				rewriteQuote(s, title, s.Find(".confluence-information-macro-body").First())
			})
	}
}

// rewritePanels turns the generic panel macro into the same labeled quote.
func rewritePanels(root *goquery.Selection) {
	root.Find("div.panel").Not(".code, .code-panel").Each(func(_ int, s *goquery.Selection) {
		label := text(s, ".panelHeader b", ".panelHeader")
		if label == "" {
			return
		}
		rewriteQuote(s, label, s.Find(".panelContent").First())
	})
}

// rewriteQuote replaces a macro with a blockquote that keeps its label and body.
// A macro without a body element is left for the unwrap step, which keeps its
// text.
func rewriteQuote(s *goquery.Selection, label string, body *goquery.Selection) {
	if body.Length() == 0 {
		return
	}
	markup, err := body.Html()
	if err != nil {
		return
	}
	s.ReplaceWithHtml("<blockquote><p><strong>" + html.EscapeString(label) + "</strong></p>" + markup + "</blockquote>")
}

// rewriteExpands makes the hidden text of an expand macro visible under its own
// title, because markdown has no collapsed section.
func rewriteExpands(root *goquery.Selection) {
	root.Find("div.expand-container").Each(func(_ int, s *goquery.Selection) {
		markup, err := s.Find(".expand-content").First().Html()
		if err != nil {
			return
		}
		title := text(s, ".expand-control-text")
		if title == "" {
			title = "Details"
		}
		s.ReplaceWithHtml("<h3>" + html.EscapeString(title) + "</h3>" + markup)
	})
}

// rewriteChildren keeps one bullet level of a children macro: the tree below it
// belongs to another fetch, not to this page.
func rewriteChildren(root *goquery.Selection) {
	root.Find("div.children-macro, div.plugin_pagetree").Each(func(_ int, s *goquery.Selection) {
		s.Find("ul ul").Remove()
		s.Find(".children-macro-title, .pagetree-title, .no-children").Remove()
	})
	root.Find("ul").Each(func(_ int, s *goquery.Selection) {
		if pageLinkList(s) {
			s.Find("ul").Remove()
		}
	})
}

// pageLinkList reports whether every top-level item of a list is a page link.
func pageLinkList(s *goquery.Selection) bool {
	items := s.ChildrenFiltered("li")
	if items.Length() == 0 {
		return false
	}
	pages := true
	items.Each(func(_ int, li *goquery.Selection) {
		href, ok := li.Find("a[href]").First().Attr("href")
		if !ok || !pageHref(href) {
			pages = false
		}
	})
	return pages
}

// pageHref reports whether a link points at a Confluence page.
func pageHref(href string) bool {
	parsed, err := url.Parse(href)
	if err != nil {
		return false
	}
	return pageID(parsed) != "" || strings.Contains(parsed.Path, "/display/")
}

// dropCreateLinks keeps the label of a "create page" link and drops its target:
// following it offers to create a page instead of reading one.
func dropCreateLinks(root *goquery.Selection) {
	root.Find("a.createlink").Each(func(_ int, s *goquery.Selection) {
		s.ReplaceWithHtml(html.EscapeString(strings.TrimSpace(s.Text())))
	})
}

// unwrapMacros keeps the visible label of an unrecognized macro and drops its
// name and parameters, which the reader never asked for.
func unwrapMacros(root *goquery.Selection) {
	root.Find("[data-macro-name], .unrendered-macro, .placeholder").Each(func(_ int, s *goquery.Selection) {
		s.Unwrap()
	})
}
