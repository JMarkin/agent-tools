package fetch

import (
	"context"
	"net/url"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
)

// Kind is one code host a link can belong to.
type Kind string

// The kinds an entry may declare. forgejo and gitea share an implementation but
// never an entry, because their names are what an owner writes.
const (
	KindGitHub  Kind = "github"
	KindGitLab  Kind = "gitlab"
	KindForgejo Kind = "forgejo"
	KindGitea   Kind = "gitea"
)

// Kinds lists every kind in the order a usage error names them.
var Kinds = []Kind{KindGitHub, KindGitLab, KindForgejo, KindGitea}

// Entry declares one code host deployment: the kind, the origin it answers on,
// the optional label and the optional token.
type Entry struct {
	Kind   Kind
	Base   string
	Name   string
	Token  string
	Source string
}

// The shared shapes stay GitHub-spelled inside until a second kind needs more:
// Family is a set of bases that may carry a path prefix, Link is a parsed URL,
// Revision is the commit one read addresses, Get is the only way to a socket.
type (
	Family   = GitHubFamily
	Link     = GitHubLink
	Shape    = LinkKind
	Revision = ResolvedRevision
	Get      = GitHubGet
)

// host is what one kind implements. No method may start a request itself: every
// request goes through Get, so the token reach stays in one place.
type host interface {
	Kind() Kind
	Parse(u *url.URL, f Family) (Link, bool)
	Resolve(ctx context.Context, e Entry, l Link, get Get) (Revision, error)
	Read(ctx context.Context, e Entry, l Link, rev Revision, get Get, limit int64) (content.Document, *client.Response, error)
	Scheme(token string) (header, value string)
}

// kinds maps a kind to its implementation, bound to the fetcher that will run
// the read. An unlisted kind is not a repository host.
var kinds = map[Kind]func(*Fetcher) host{
	KindGitHub: func(f *Fetcher) host { return githubHost{f: f} },
}

// HostFor returns the implementation of kind, or false for a kind this build
// does not read.
func (f *Fetcher) HostFor(k Kind) (host, bool) {
	build, ok := kinds[k]
	if !ok {
		return nil, false
	}
	return build(f), true
}

// familyOf returns the bases one entry may reach. github.com has its own
// siblings; every other deployment stands for itself.
func familyOf(e Entry) Family {
	switch e.Kind {
	case KindGitHub:
		return familyFor(hostOf(baseHost(e.Base)))
	default:
		return Family{}
	}
}

// baseHost strips the scheme from an entry base, leaving host[:port][/path].
func baseHost(base string) string {
	base = strings.TrimSpace(base)
	if i := strings.Index(base, "://"); i >= 0 {
		base = base[i+3:]
	}
	return strings.TrimSuffix(base, "/")
}

// Parse reports the entry whose kind recognizes the URL, and the parsed link.
// The first entry wins. The caller keeps the page path when no entry claims it.
func Parse(u *url.URL, entries []Entry) (Entry, Link, bool) {
	for _, e := range entries {
		h, ok := kinds[e.Kind]
		if !ok || h == nil {
			continue
		}
		link, ok := h(nil).Parse(u, familyOf(e))
		if ok {
			return e, link, true
		}
	}
	return Entry{}, Link{}, false
}

// Applies reports whether this entry's credential may answer for this URL.
func Applies(u *url.URL, e Entry) bool {
	h, ok := kinds[e.Kind]
	if !ok || h == nil {
		return false
	}
	fam := familyOf(e)
	if u == nil || u.Host == "" || !fam.allows(u.Host) {
		return false
	}
	_, isLink := h(nil).Parse(u, fam)
	return isLink
}
