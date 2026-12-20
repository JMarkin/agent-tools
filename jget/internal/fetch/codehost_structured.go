package fetch

import (
	"bytes"
	"io/fs"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Structured binds an explicit ref and path to a parsed repository root or Gist.
func Structured(entry Entry, link Link, ref, path string) (Link, error) {
	if err := link.validateSelectors(entry, ref, path); err != nil {
		return Link{}, err
	}
	link.RequestedRef, link.RequestedPath = ref, path
	if link.GistID != "" {
		return link, nil
	}
	if link.Shape != ShapeRoot || len(link.RefPath) != 0 {
		return Link{}, errs.New(errs.Usage, "use a repository root URL with a separate ref or path")
	}
	if entry.Kind == KindGitLab && len(link.Tail) != 0 {
		link.Project = strings.Join(link.Tail, "/")
		link.Tail = nil
	}
	if link.Project == "" {
		return Link{}, errs.New(errs.Usage, "expected a repository root URL")
	}
	// A single atomic candidate prevents prefix fallback, even when the ref contains slashes.
	if ref != "" {
		link.RefPath = []string{ref}
	}
	if path != "" {
		link.Shape = ShapeTree
	}
	return link, nil
}

func (l Link) validateSelectors(entry Entry, ref, path string) error {
	if entry.Kind != l.Kind || kinds[entry.Kind] == nil {
		return errs.New(errs.Usage, "expected a matching code host entry")
	}
	for _, value := range []string{ref, path} {
		if value != "" && (!fs.ValidPath(value) || value == "." || strings.ContainsAny(value, "\x00\r\n")) {
			return errs.New(errs.Usage, "expected a relative repository path and ref without empty, . or .. segments")
		}
	}
	return nil
}

func (l Link) contentPath(rev Revision) string {
	if l.RequestedPath != "" || rev.Segments <= 0 || rev.Segments > len(l.RefPath) {
		return l.RequestedPath
	}
	return strings.Join(l.RefPath[rev.Segments:], "/")
}

// A one-file directory is an array; only an object denotes the file itself.
func contentsFile(resp *client.Response, entries []githubEntry) bool {
	return kindOf(entries) == "file" && bytes.HasPrefix(bytes.TrimSpace(resp.Body), []byte("{"))
}
