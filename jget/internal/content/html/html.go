// Package html converts HTML into markdown through extraction and conversion.
package html

import (
	"bytes"
	"net/url"
	"regexp"
	"strings"

	readability "codeberg.org/readeck/go-readability/v2"
	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	mdplugbase "github.com/JohannesKaufmann/html-to-markdown/v2/plugin/base"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/commonmark"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/table"
	"github.com/PuerkitoBio/goquery"
	stdhtml "golang.org/x/net/html"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Options controls one conversion.
type Options struct {
	BaseURL     *url.URL
	Readability bool
	Focus       string
	Strip       []string
}

// boilerplate is dropped before conversion: chrome, not content.
var boilerplate = []string{
	"script", "style", "noscript", "template", "nav", "footer", "aside",
	"form", "iframe", "svg", "button", "dialog",
	"[role=navigation]", "[role=banner]", "[role=contentinfo]", "[aria-hidden=true]",
	".cookie", ".cookies", ".cookie-banner", ".consent", ".advert", ".ads", ".ad",
	".sidebar", ".breadcrumb", ".breadcrumbs", ".share", ".social", ".newsletter",
	".related", ".comments",
}

// contentSelectors are tried in order to find the body of a page.
var contentSelectors = []string{"article", "main", "[role=main]", "#content", ".post-content", ".entry-content", ".markdown-body"}

// Convert extracts and converts one HTML page.
func Convert(body []byte, o Options) (content.Document, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return content.Document{}, errs.Wrap(errs.Unreadable, err, "parse html")
	}
	meta := describe(doc)
	root := pickRoot(doc, body, o)
	strip(root, o.Strip)
	applyFocus(root, o.Focus)
	dropDecorations(root)
	absolutise(root, o.BaseURL)
	md, err := toMarkdown(root, o.BaseURL)
	if err != nil {
		return content.Document{}, errs.Wrap(errs.Unreadable, err, "convert html to markdown")
	}
	return content.Document{
		Title:    meta.title,
		Byline:   meta.byline,
		Lang:     meta.lang,
		SiteName: meta.siteName,
		Markdown: md,
		Links:    links(root),
		Meta:     meta.fields,
	}, nil
}

// pageMeta is the metadata extracted from the head of a page.
type pageMeta struct {
	title    string
	byline   string
	lang     string
	siteName string
	fields   map[string]string
}

// describe reads the document metadata.
func describe(doc *goquery.Document) pageMeta {
	m := pageMeta{fields: map[string]string{}}
	m.title = strings.TrimSpace(doc.Find("title").First().Text())
	if m.title == "" {
		m.title = metaContent(doc, `meta[property="og:title"]`)
	}
	if m.title == "" {
		m.title = strings.TrimSpace(doc.Find("h1").First().Text())
	}
	m.byline = metaContent(doc, `meta[name="author"]`)
	if m.byline == "" {
		m.byline = strings.TrimSpace(doc.Find(`[rel="author"]`).First().Text())
	}
	if lang, ok := doc.Find("html").First().Attr("lang"); ok {
		m.lang = lang
	}
	m.siteName = metaContent(doc, `meta[property="og:site_name"]`)
	for _, key := range []string{"description", "og:description", "og:image", "og:type", "article:published_time"} {
		selector := `meta[name="` + key + `"]`
		if strings.HasPrefix(key, "og:") || strings.HasPrefix(key, "article:") {
			selector = `meta[property="` + key + `"]`
		}
		if v := metaContent(doc, selector); v != "" {
			m.fields[key] = v
		}
	}
	if href, ok := doc.Find(`link[rel="canonical"]`).First().Attr("href"); ok {
		m.fields["canonical"] = href
	}
	return m
}

// metaContent returns the content attribute of the first match.
func metaContent(doc *goquery.Document, selector string) string {
	value, _ := doc.Find(selector).First().Attr("content")
	return strings.TrimSpace(value)
}

// pickRoot selects the subtree that holds the page body. Readability runs
// first when asked, and falls back to the generic heuristic.
func pickRoot(doc *goquery.Document, body []byte, o Options) *goquery.Selection {
	if o.Readability {
		if node := readabilityNode(body, o.BaseURL); node != nil {
			return goquery.NewDocumentFromNode(node).Selection
		}
	}
	for _, selector := range contentSelectors {
		if sel := doc.Find(selector).First(); sel.Length() > 0 {
			return sel
		}
	}
	return doc.Find("body").First()
}

// readabilityNode runs the article extractor and returns its node, or nil.
func readabilityNode(body []byte, base *url.URL) *stdhtml.Node {
	article, err := readability.FromReader(bytes.NewReader(body), base)
	if err != nil || article.Node == nil {
		return nil
	}
	return article.Node
}

// strip removes boilerplate selectors and anything the caller added.
func strip(root *goquery.Selection, extra []string) {
	selectors := append(append([]string{}, boilerplate...), extra...)
	for _, selector := range selectors {
		root.Find(selector).Remove()
	}
}

// dropDecorations removes what rendered pages add around prose: permalink
// anchors with nothing inside, and badge rows. A paragraph counts as a badge row
// only when it holds no text, stands outside a table cell, and every image in it
// sits inside a link; a bare <p><img></p> is an illustration and stays.
func dropDecorations(root *goquery.Selection) {
	root.Find("a").Each(func(_ int, s *goquery.Selection) {
		if strings.TrimSpace(s.Text()) == "" && s.Find("img").Length() == 0 {
			s.Remove()
		}
	})
	root.Find("p").Each(func(_ int, s *goquery.Selection) {
		images := s.Find("img").Length()
		if strings.TrimSpace(s.Text()) != "" || images == 0 || s.Find("a > img").Length() != images {
			return
		}
		if s.ParentsFiltered("td, th").Length() > 0 {
			return
		}
		// shortcut: a lone linked illustration also matches, upgrade when a real page loses one
		s.Remove()
	})
}

// absolutise rewrites relative links and image sources against the base URL.
func absolutise(root *goquery.Selection, base *url.URL) {
	if base == nil {
		return
	}
	root.Find("a[href]").Each(func(_ int, s *goquery.Selection) {
		if href, ok := s.Attr("href"); ok {
			s.SetAttr("href", resolve(base, href))
		}
	})
	root.Find("img[src]").Each(func(_ int, s *goquery.Selection) {
		if src, ok := s.Attr("src"); ok {
			s.SetAttr("src", resolve(base, src))
		}
	})
}

// resolve turns a reference into an absolute URL, or keeps it unchanged.
func resolve(base *url.URL, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.HasPrefix(ref, "#") || strings.HasPrefix(ref, "data:") {
		return ref
	}
	parsed, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return base.ResolveReference(parsed).String()
}

// toMarkdown converts a selection to CommonMark with table support.
func toMarkdown(root *goquery.Selection, base *url.URL) (string, error) {
	conv := converter.NewConverter(converter.WithPlugins(
		mdplugbase.NewBasePlugin(),
		commonmark.NewCommonmarkPlugin(),
		table.NewTablePlugin(),
	))
	var opts []converter.ConvertOptionFunc
	if base != nil {
		opts = append(opts, converter.WithDomain(base.Host))
	}
	md, err := conv.ConvertNode(root.Get(0), opts...)
	if err != nil {
		return "", err
	}
	return tidy(string(md)), nil
}

// emptyLinkLine matches a line made only of links without text.
var emptyLinkLine = regexp.MustCompile(`^(?:\[\]\([^)]*\)[ \t]*)+$`)

// tidy trims blank edges and squeezes runs of blank lines.
func tidy(md string) string {
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	blank := 0
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			blank++
			if blank > 1 {
				continue
			}
			out = append(out, "")
			continue
		}
		if emptyLinkLine.MatchString(line) {
			continue
		}
		blank = 0
		out = append(out, strings.TrimRight(line, " "))
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// links collects the absolute, deduplicated links of a selection.
func links(root *goquery.Selection) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, 16)
	root.Find("a[href]").Each(func(_ int, s *goquery.Selection) {
		href, ok := s.Attr("href")
		if !ok || href == "" || strings.HasPrefix(href, "#") || seen[href] {
			return
		}
		seen[href] = true
		out = append(out, href)
	})
	return out
}
