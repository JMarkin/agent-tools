package site

import (
	"net/url"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
)

// LinkedIn reads the oEmbed metadata of a profile, company or post page.
type LinkedIn struct{}

// Name implements Provider.
func (LinkedIn) Name() string { return "linkedin" }

// Match implements Provider.
func (LinkedIn) Match(u *url.URL) bool {
	return inDomain(u, "linkedin.com")
}

// Extract implements Provider.
func (LinkedIn) Extract(body []byte, u *url.URL) (content.Document, error) {
	doc, err := parse(body)
	if err != nil {
		return content.Document{}, err
	}
	return metadata("linkedin", doc, u)
}
