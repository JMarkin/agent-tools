package site

import (
	"net/url"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// X reads tweets from x.com and twitter.com.
type X struct{}

// Name implements Provider.
func (X) Name() string { return "x" }

// Match implements Provider.
func (X) Match(u *url.URL) bool {
	return inDomain(u, "x.com") || inDomain(u, "twitter.com")
}

// Extract implements Provider. The tweet article wins; the og tags are the
// fallback for the script-less shell of the page.
func (X) Extract(body []byte, u *url.URL) (content.Document, error) {
	doc, err := parse(body)
	if err != nil {
		return content.Document{}, err
	}
	author := text(doc, `article[data-testid="tweet"] [data-testid="User-Name"] span`, `[data-testid="User-Name"] span`)
	title := meta(doc, `meta[property="og:title"]`)
	if title == "" && author != "" {
		title = author + " on X"
	}
	md := meta(doc, `meta[property="og:description"]`)
	if tweet := first(doc, `article[data-testid="tweet"] [data-testid="tweetText"]`, `[data-testid="tweetText"]`); tweet != nil {
		md, err = convert(tweet, u)
		if err != nil {
			return content.Document{}, err
		}
	}
	if strings.TrimSpace(md) == "" {
		return content.Document{}, errs.New(errs.Unreadable, "no tweet text")
	}
	return content.Document{
		Title:    title,
		Byline:   author,
		SiteName: "X",
		Provider: "x",
		Markdown: md,
	}, nil
}
