package site

import (
	"net/url"
	"regexp"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Mastodon reads status pages of any ActivityPub host. The host itself cannot
// be recognized, so the /@user/<id> status path is the marker.
type Mastodon struct{}

// statusPath is the status URL shape every Mastodon web client uses.
var statusPath = regexp.MustCompile(`^/@[^/]+/\d+`)

// Name implements Provider.
func (Mastodon) Name() string { return "mastodon" }

// Match implements Provider.
func (Mastodon) Match(u *url.URL) bool {
	return statusPath.MatchString(u.Path)
}

// Extract implements Provider.
func (Mastodon) Extract(body []byte, u *url.URL) (content.Document, error) {
	doc, err := parse(body)
	if err != nil {
		return content.Document{}, err
	}
	status := first(doc, ".status__content", ".e-content")
	if status == nil {
		return content.Document{}, errs.New(errs.Unreadable, "no status content")
	}
	md, err := convert(status, u)
	if err != nil {
		return content.Document{}, err
	}
	return content.Document{
		Title:    text(doc, ".display-name", ".p-author .h-card"),
		Byline:   text(doc, ".display-name__account", ".account__acct"),
		SiteName: u.Hostname(),
		Provider: "mastodon",
		Markdown: md,
	}, nil
}
