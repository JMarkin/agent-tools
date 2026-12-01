package site

import (
	"bytes"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content/html"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// finder is a queryable subtree: a document or a selection.
type finder interface {
	Find(selector string) *goquery.Selection
}

// parse reads a body into a queryable document.
func parse(body []byte) (*goquery.Document, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil, errs.Wrap(errs.Unreadable, err, "parse html")
	}
	return doc, nil
}

// fragment converts an HTML fragment through the generic extractor.
func fragment(markup string, base *url.URL, strip ...string) (string, error) {
	page := []byte("<html><body>" + markup + "</body></html>")
	doc, err := html.Convert(page, html.Options{BaseURL: base, Strip: strip})
	if err != nil {
		return "", err
	}
	return doc.Markdown, nil
}

// convert renders the inner HTML of one element as markdown.
func convert(sel *goquery.Selection, base *url.URL, strip ...string) (string, error) {
	markup, err := sel.Html()
	if err != nil {
		return "", errs.Wrap(errs.Unreadable, err, "read html fragment")
	}
	return fragment(markup, base, strip...)
}

// convertAll renders every element of a selection and joins the parts.
func convertAll(nodes *goquery.Selection, base *url.URL) (string, error) {
	parts := make([]string, 0, nodes.Length())
	var failure error
	nodes.Each(func(_ int, s *goquery.Selection) {
		if failure != nil {
			return
		}
		md, err := convert(s, base)
		if err != nil {
			failure = err
			return
		}
		if md != "" {
			parts = append(parts, md)
		}
	})
	if failure != nil {
		return "", failure
	}
	return strings.Join(parts, "\n\n"), nil
}

// first returns the first element matching any selector, or nil.
func first(root finder, selectors ...string) *goquery.Selection {
	for _, selector := range selectors {
		if sel := root.Find(selector).First(); sel.Length() > 0 {
			return sel
		}
	}
	return nil
}

// text returns the trimmed text of the first matching selector.
func text(root finder, selectors ...string) string {
	if sel := first(root, selectors...); sel != nil {
		return strings.TrimSpace(sel.Text())
	}
	return ""
}

// meta returns the content attribute of the first matching meta tag.
func meta(root finder, selectors ...string) string {
	sel := first(root, selectors...)
	if sel == nil {
		return ""
	}
	value, _ := sel.Attr("content")
	return strings.TrimSpace(value)
}

// pageTitle returns the og title, then the document title, then the first h1.
func pageTitle(root finder) string {
	if og := meta(root, `meta[property="og:title"]`); og != "" {
		return og
	}
	return text(root, "title", "h1")
}

// host is the lowercased hostname without a port.
func host(u *url.URL) string {
	return strings.ToLower(u.Hostname())
}

// OriginKey is scheme://host:port with the scheme's default port made explicit,
// so https://host and https://host:443 name one origin.
func OriginKey(u *url.URL) string {
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Hostname()) + ":" + portOf(u)
}

// portOf returns the port of the URL, or the default of its scheme.
func portOf(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	switch strings.ToLower(u.Scheme) {
	case "http":
		return "80"
	case "https":
		return "443"
	default:
		return ""
	}
}

// inDomain reports whether the host is the domain or one of its subdomains.
func inDomain(u *url.URL, domain string) bool {
	h := host(u)
	return h == domain || strings.HasSuffix(h, "."+domain)
}

// metadata builds the metadata-only document of a social page. Scraped content
// is never used there: the sites answer bots with a login wall.
func metadata(name string, doc *goquery.Document, u *url.URL) (content.Document, error) {
	title := meta(doc, `meta[property="og:title"]`)
	description := meta(doc,
		`meta[property="og:description"]`,
		`meta[name="twitter:description"]`,
		`meta[name="description"]`,
	)
	if title == "" && description == "" {
		return content.Document{}, errs.New(errs.Unreadable, "%s page carries no oembed metadata", name)
	}
	parts := make([]string, 0, 3)
	if title != "" {
		parts = append(parts, "# "+title)
	}
	if description != "" {
		parts = append(parts, description)
	}
	parts = append(parts, "Source: "+u.String())
	return content.Document{
		Title:    title,
		SiteName: name,
		Provider: name,
		Markdown: strings.Join(parts, "\n\n"),
	}, nil
}
