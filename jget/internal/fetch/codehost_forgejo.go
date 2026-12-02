package fetch

import (
	"context"
	"net/url"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// forgejoHost reads Forgejo and Gitea deployments. The two kinds share this
// implementation; kind carries the name the entry declared and the label a
// message shows.
type forgejoHost struct {
	f    *Fetcher
	kind Kind
}

// Kind names the kind this adapter implements.
func (h forgejoHost) Kind() Kind { return h.kind }

// Parse reports the src/branch, src/tag, src/commit and raw shapes. The stub
// claims nothing yet.
func (forgejoHost) Parse(*url.URL, Family) (Link, bool) { return Link{}, false }

// Resolve turns a link's ref and path tail into one commit.
func (forgejoHost) Resolve(context.Context, Entry, Link, Get) (Revision, error) {
	return Revision{}, errs.New(errs.NotFound, "forgejo reads are not implemented")
}

// Read builds the document for the resolved revision.
func (forgejoHost) Read(context.Context, Entry, Link, Revision, Get, int64) (content.Document, *client.Response, error) {
	return content.Document{}, nil, errs.New(errs.NotFound, "forgejo reads are not implemented")
}

// Scheme is the authorization form Forgejo and Gitea accept; an empty token
// sends none.
func (forgejoHost) Scheme(token string) (header, value string) {
	if token == "" {
		return "", ""
	}
	return "Authorization", "token " + token
}
