package site

import (
	"net/url"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Wikipedia reads article pages from wikipedia.org, including mobile hosts.
type Wikipedia struct{}

// chrome is the Wikipedia furniture that never belongs to an article.
var chrome = []string{".mw-editsection", ".navbox", ".infobox", ".printfooter", ".mw-jump-link", ".toc", "#toc"}

// Name implements Provider.
func (Wikipedia) Name() string { return "wikipedia" }

// Match implements Provider.
func (Wikipedia) Match(u *url.URL) bool {
	return inDomain(u, "wikipedia.org")
}

// Extract implements Provider.
func (Wikipedia) Extract(body []byte, u *url.URL) (content.Document, error) {
	doc, err := parse(body)
	if err != nil {
		return content.Document{}, err
	}
	article := first(doc, "#mw-content-text")
	if article == nil {
		return content.Document{}, errs.New(errs.Unreadable, "no article body")
	}
	title := text(doc, "#firstHeading", "h1")
	if title == "" {
		title = pageTitle(doc)
	}
	md, err := convert(article, u, chrome...)
	if err != nil {
		return content.Document{}, err
	}
	return content.Document{
		Title:    title,
		SiteName: "Wikipedia",
		Provider: "wikipedia",
		Markdown: md,
	}, nil
}
