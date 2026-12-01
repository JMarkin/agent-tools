package site

import (
	"net/url"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Substack reads newsletter posts from *.substack.com.
type Substack struct{}

// Name implements Provider.
func (Substack) Name() string { return "substack" }

// Match implements Provider.
func (Substack) Match(u *url.URL) bool {
	return inDomain(u, "substack.com")
}

// Extract implements Provider. The body wrapper keeps the post header and the
// subscribe form out of the markdown.
func (Substack) Extract(body []byte, u *url.URL) (content.Document, error) {
	doc, err := parse(body)
	if err != nil {
		return content.Document{}, err
	}
	post := first(doc, ".body.markup", "article.post")
	if post == nil {
		return content.Document{}, errs.New(errs.Unreadable, "no post body")
	}
	md, err := convert(post, u, ".subscription-widget-wrap", ".post-footer")
	if err != nil {
		return content.Document{}, err
	}
	return content.Document{
		Title:    text(doc, ".post-title", "h1"),
		Byline:   text(doc, ".byline-names", ".author-name"),
		SiteName: "Substack",
		Provider: "substack",
		Markdown: md,
	}, nil
}
