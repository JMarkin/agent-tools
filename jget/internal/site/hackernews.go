package site

import (
	"net/url"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// HackerNews reads item pages from news.ycombinator.com.
type HackerNews struct{}

// Name implements Provider.
func (HackerNews) Name() string { return "hackernews" }

// Match implements Provider.
func (HackerNews) Match(u *url.URL) bool {
	return host(u) == "news.ycombinator.com" && strings.HasPrefix(u.Path, "/item")
}

// Extract implements Provider. Comments keep their own position in the thread
// order, one markdown block each.
func (HackerNews) Extract(body []byte, u *url.URL) (content.Document, error) {
	doc, err := parse(body)
	if err != nil {
		return content.Document{}, err
	}
	title := text(doc, ".titleline a", ".titleline", ".storylink")
	if title == "" {
		return content.Document{}, errs.New(errs.Unreadable, "no story title")
	}
	md, err := convertAll(doc.Find(".comment-tree .commtext"), u)
	if err != nil {
		return content.Document{}, err
	}
	return content.Document{
		Title:    title,
		SiteName: "Hacker News",
		Provider: "hackernews",
		Markdown: md,
	}, nil
}
