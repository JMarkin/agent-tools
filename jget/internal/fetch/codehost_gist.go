package fetch

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

const gistRawHost = "gist.githubusercontent.com"

func isGistHost(host string) bool {
	return strings.EqualFold(host, "gist.github.com") || strings.EqualFold(host, gistRawHost)
}

var (
	gistPage        = regexp.MustCompile(`^/(?:[A-Za-z0-9-]+/)??([a-fA-F0-9]+)(?:/([a-fA-F0-9]{40}))?/?$`)
	gistRaw         = regexp.MustCompile(`^/[A-Za-z0-9-]+/([a-fA-F0-9]+)/raw/(?:([a-fA-F0-9]{40})/)?([^/]+)$`)
	gistLines       = regexp.MustCompile(`-L\d+(?:-L?\d+)?$`)
	gistPunctuation = regexp.MustCompile(`[^\pL\pN_-]`)
)

func parseGist(u *url.URL, family Family) (Link, bool) {
	if family.Origin != defaultGitHubHost || u.Scheme != "https" || u.User != nil {
		return Link{}, false
	}
	parts := gistParts(u)
	if parts == nil {
		return Link{}, false
	}
	l := Link{Kind: KindGitHub, Base: family.Origin, Project: "gist/" + parts[1], GistID: parts[1], Shape: ShapeRoot, Anchor: u.Fragment}
	if parts[2] != "" {
		l.RefPath = []string{parts[2]}
	}
	if strings.HasPrefix(l.Anchor, "file-") {
		l.Shape = ShapeFile
	}
	if len(parts) == 4 {
		name, err := url.PathUnescape(parts[3])
		if err != nil || strings.ContainsAny(name, "/\\\x00") {
			return Link{}, false
		}
		l.Shape, l.Tail = ShapeRaw, []string{name}
	}
	return l, true
}

func gistParts(u *url.URL) []string {
	if strings.EqualFold(u.Host, gistRawHost) || strings.Contains(u.EscapedPath(), "/raw/") {
		return gistRaw.FindStringSubmatch(u.EscapedPath())
	}
	return gistPage.FindStringSubmatch(u.EscapedPath())
}

type githubGist struct {
	History []struct {
		Version string `json:"version"`
	} `json:"history"`
	Truncated bool                `json:"truncated"`
	Files     map[string]gistFile `json:"files"`
}

type gistFile struct {
	Content   *string `json:"content"`
	Size      *int64  `json:"size"`
	Truncated bool    `json:"truncated"`
	Encoding  string  `json:"encoding"`
}

func (r githubRead) gist(ctx context.Context, commit string) (githubGist, *client.Response, error) {
	path := "/gists/" + escapeSegment(r.link.GistID)
	if commit != "" {
		path += "/" + escapeSegment(commit)
	}
	resp, err := r.get(ctx, parseURL(hostURL(r.family.API, path)), githubAccept)
	if err != nil {
		return githubGist{}, nil, err
	}
	if resp.Truncated || !utf8.Valid(resp.Body) {
		return githubGist{}, nil, errs.New(errs.Unreadable, "incomplete or invalid GitHub Gist response")
	}
	gist, err := decodeJSON[githubGist](resp.Body)
	if err != nil {
		return githubGist{}, nil, errs.New(errs.Unreadable, "invalid GitHub Gist JSON")
	}
	// The API embeds sibling files and signed URLs. Archive only the selected representation.
	selected := *resp
	selected.Body = nil
	selected.Header = resp.Header.Clone()
	if selected.Header == nil {
		selected.Header = make(http.Header)
	}
	return gist, &selected, nil
}

func (r githubRead) resolveGist(ctx context.Context) (Revision, error) {
	ref := r.link.RequestedRef
	if ref == "" && len(r.link.RefPath) > 0 {
		ref = r.link.RefPath[0]
	}
	if ref != "" {
		if !isCommitID(ref) {
			return Revision{}, errs.New(errs.Usage, "a gist revision must be a full commit ID")
		}
		return Revision{Ref: ref, Commit: ref}, nil
	}
	gist, _, err := r.gist(ctx, "")
	if err != nil {
		return Revision{}, err
	}
	if len(gist.History) == 0 || !isCommitID(gist.History[0].Version) {
		return Revision{}, errs.New(errs.Unreadable, "gist has no current revision")
	}
	commit := gist.History[0].Version
	return Revision{Ref: commit, Commit: commit, Default: true}, nil
}

func (r githubRead) readGist(ctx context.Context, rev Revision, limit int64) (content.Document, *client.Response, error) {
	gist, resp, err := r.gist(ctx, rev.Commit)
	if err != nil {
		return content.Document{}, nil, err
	}
	if gist.Truncated || len(gist.Files) == 0 {
		return content.Document{}, nil, errs.New(errs.Unreadable, "incomplete gist file list")
	}
	name, err := gist.filename(r.link)
	if err != nil {
		return content.Document{}, nil, err
	}
	if name == "" {
		entries := make([]githubEntry, 0, len(gist.Files))
		for _, key := range slices.Sorted(maps.Keys(gist.Files)) {
			entry := githubEntry{Name: key, Type: "file"}
			if size := gist.Files[key].Size; size != nil {
				entry.Size = *size
			}
			entries = append(entries, entry)
		}
		doc := listingDocument(r.link, rev, "", entries)
		resp.Header.Set("Content-Type", "text/markdown; charset=utf-8")
		resp.Body = []byte(doc.Markdown)
		return doc, resp, nil
	}
	file, ok := gist.Files[name]
	if !ok {
		return content.Document{}, nil, notFoundf("gist file not found")
	}
	body, err := file.text(limit)
	if err != nil {
		return content.Document{}, nil, err
	}
	resp.Header.Set("Content-Type", "text/plain; charset=utf-8")
	resp.Body = body
	return fileDocument(r.link, rev, name, body), resp, nil
}

func (g githubGist) filename(l Link) (string, error) {
	if l.RequestedPath != "" {
		return l.RequestedPath, nil
	}
	if len(l.Tail) > 0 {
		return l.Tail[0], nil
	}
	if !strings.HasPrefix(l.Anchor, "file-") {
		return "", nil
	}
	anchor := gistLines.ReplaceAllString(l.Anchor, "")
	var match string
	for name := range g.Files {
		if "file-"+gistPunctuation.ReplaceAllString(strings.ToLower(name), "-") != anchor {
			continue
		}
		if match != "" {
			return "", errs.New(errs.Usage, "ambiguous gist file anchor; specify the exact path")
		}
		match = name
	}
	if match == "" {
		return "", notFoundf("gist file anchor not found")
	}
	return match, nil
}

func (f gistFile) text(limit int64) ([]byte, error) {
	if f.Truncated || f.Content == nil || (f.Encoding != "" && f.Encoding != "utf-8") {
		return nil, errs.New(errs.Unreadable, "gist file is truncated or not text")
	}
	size := int64(len(*f.Content))
	if size > limit || (f.Size != nil && *f.Size != size) {
		return nil, errs.New(errs.Unreadable, "gist file size mismatch or over byte limit")
	}
	if strings.IndexByte(*f.Content, 0) >= 0 {
		return nil, errs.New(errs.Unreadable, "gist file contains a NUL byte")
	}
	return []byte(*f.Content), nil
}
