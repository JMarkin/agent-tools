package site

import (
	"net/url"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
)

// Instagram reads the oEmbed metadata of a post or profile page.
type Instagram struct{}

// Name implements Provider.
func (Instagram) Name() string { return "instagram" }

// Match implements Provider.
func (Instagram) Match(u *url.URL) bool {
	return inDomain(u, "instagram.com")
}

// Extract implements Provider.
func (Instagram) Extract(body []byte, u *url.URL) (content.Document, error) {
	doc, err := parse(body)
	if err != nil {
		return content.Document{}, err
	}
	return metadata("instagram", doc, u)
}
