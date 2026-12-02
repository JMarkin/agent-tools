package fetch

import (
	"context"
	"net/url"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// gitlabHost reads a GitLab deployment: the page grammar uses the /-/ marker and
// subgroup projects are one path, so parsing alone cannot always tell a project
// from a directory and Resolve settles it.
type gitlabHost struct{ f *Fetcher }

// Kind names the kind this adapter implements.
func (gitlabHost) Kind() Kind { return KindGitLab }

// Parse reports the GitLab page shapes it knows. The stub claims nothing yet.
func (gitlabHost) Parse(*url.URL, Family) (Link, bool) { return Link{}, false }

// Resolve turns a link's ref and path tail into one commit.
func (gitlabHost) Resolve(context.Context, Entry, Link, Get) (Revision, error) {
	return Revision{}, errs.New(errs.NotFound, "gitlab reads are not implemented")
}

// Read builds the document for the resolved revision.
func (gitlabHost) Read(context.Context, Entry, Link, Revision, Get, int64) (content.Document, *client.Response, error) {
	return content.Document{}, nil, errs.New(errs.NotFound, "gitlab reads are not implemented")
}

// Scheme is the authorization form GitLab requires; an empty token sends none.
func (gitlabHost) Scheme(token string) (header, value string) {
	if token == "" {
		return "", ""
	}
	return "PRIVATE-TOKEN", token
}
