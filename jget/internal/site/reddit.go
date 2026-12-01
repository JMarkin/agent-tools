package site

import (
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Reddit reads posts from reddit.com.
type Reddit struct{}

// postParts is what a Reddit page yields.
type postParts struct {
	title    string
	author   string
	markdown string
}

// Name implements Provider.
func (Reddit) Name() string { return "reddit" }

// Match implements Provider.
func (Reddit) Match(u *url.URL) bool {
	return inDomain(u, "reddit.com")
}

// Extract implements Provider. New Reddit serves a <shreddit-post> element,
// old Reddit a .post block.
func (Reddit) Extract(body []byte, u *url.URL) (content.Document, error) {
	doc, err := parse(body)
	if err != nil {
		return content.Document{}, err
	}
	var parts postParts
	if post := first(doc, "shreddit-post"); post != nil {
		parts, err = shredditPost(post, u)
	} else {
		parts, err = legacyPost(doc, u)
	}
	if err != nil {
		return content.Document{}, err
	}
	if parts.title == "" && parts.markdown == "" {
		return content.Document{}, errs.New(errs.Unreadable, "no post found")
	}
	return content.Document{
		Title:    parts.title,
		Byline:   parts.author,
		SiteName: "Reddit",
		Provider: "reddit",
		Markdown: parts.markdown,
	}, nil
}

// shredditPost reads the attributes and body slot of a <shreddit-post>.
func shredditPost(post *goquery.Selection, u *url.URL) (postParts, error) {
	parts := postParts{}
	parts.title, _ = post.Attr("post-title")
	parts.author, _ = post.Attr("author")
	sel := first(post, `[slot="text-body"]`, "#text-body")
	if sel == nil {
		return parts, nil
	}
	md, err := convert(sel, u)
	if err != nil {
		return postParts{}, err
	}
	parts.markdown = md
	return parts, nil
}

// legacyPost reads an old Reddit .post block.
func legacyPost(doc *goquery.Document, u *url.URL) (postParts, error) {
	post := first(doc, ".post", ".thing")
	if post == nil {
		return postParts{}, nil
	}
	parts := postParts{title: text(post, "a.title", ".title")}
	sel := first(post, ".usertext-body .md", ".usertext-body", "#text-body")
	if sel == nil {
		return parts, nil
	}
	md, err := convert(sel, u)
	if err != nil {
		return postParts{}, err
	}
	parts.markdown = strings.TrimSpace(md)
	return parts, nil
}
