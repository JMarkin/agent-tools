package site

import (
	"net/url"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// StackOverflow reads question pages from Stack Overflow and the Stack
// Exchange network.
type StackOverflow struct{}

// Name implements Provider.
func (StackOverflow) Name() string { return "stackoverflow" }

// Match implements Provider.
func (StackOverflow) Match(u *url.URL) bool {
	return inDomain(u, "stackoverflow.com") || inDomain(u, "stackexchange.com")
}

// Extract implements Provider. Every answer body keeps its own block, so the
// agent sees the vote order of the thread.
func (StackOverflow) Extract(body []byte, u *url.URL) (content.Document, error) {
	doc, err := parse(body)
	if err != nil {
		return content.Document{}, err
	}
	title := text(doc, "#question-header h1", "h1 a.question-hyperlink", "h1")
	if title == "" {
		return content.Document{}, errs.New(errs.Unreadable, "no question title")
	}
	posts := doc.Find(".js-post-body")
	if posts.Length() == 0 {
		return content.Document{}, errs.New(errs.Unreadable, "no post bodies")
	}
	md, err := convertAll(posts, u)
	if err != nil {
		return content.Document{}, err
	}
	return content.Document{
		Title:    title,
		SiteName: "Stack Overflow",
		Provider: "stackoverflow",
		Markdown: md,
	}, nil
}
