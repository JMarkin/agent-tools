package fetch

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/archive"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Route reserves unrecognized pages on code hosts for local handling.
func Route(target *url.URL, entries []Entry) string {
	entries = (&Fetcher{}).codeHostEntries(target, Options{CodeHosts: entries})
	if _, _, ok := Parse(target, entries); ok {
		return "git"
	}
	name := strings.TrimSuffix(strings.ToLower(target.Hostname()), ".")
	for _, entry := range entries {
		for _, host := range familyOf(entry).hostsOf() {
			if name == strings.ToLower((&url.URL{Host: host}).Hostname()) {
				return "local"
			}
		}
	}
	switch name {
	case "github.com", "api.github.com", "codeload.github.com", "gist.github.com", "gitlab.com", "codeberg.org":
		return "local"
	}
	if name == "githubusercontent.com" || strings.HasSuffix(name, ".githubusercontent.com") {
		return "local"
	}
	return "web"
}

type gitRequest struct {
	host  host
	entry Entry
	link  Link
}

func (f *Fetcher) prepareGit(o *Options) error {
	target, err := url.Parse(o.URL)
	if err != nil {
		return errs.New(errs.Usage, "invalid URL")
	}
	h, entry, link, ok := f.claim(target, *o)
	if !ok || !o.canReadGit() {
		if o.GitOnly {
			return errs.New(errs.Usage, "expected a repository or Gist on a configured code host; use web_fetch for pages")
		}
		return nil
	}
	if o.GitRef != "" || o.GitPath != "" {
		link, err = Structured(entry, link, o.GitRef, o.GitPath)
		if err != nil {
			return err
		}
	}
	// Code-host APIs never need the page query; it may contain a signed token.
	target.RawQuery, target.ForceQuery = "", false
	o.URL = target.String()
	o.git = &gitRequest{h, entry, link}
	return nil
}

func (o Options) canReadGit() bool {
	return !o.RawHTML && len(o.Body) == 0 && (o.Method == "" || o.Method == http.MethodGet)
}

// The archive strips fragments, but a Gist anchor can select a different file.
func (o Options) cacheIdentity() string {
	if o.git == nil {
		return o.CredFP
	}
	anchor := ""
	if o.git.link.GistID != "" {
		anchor = o.git.link.Anchor
	}
	if o.GitRef == "" && o.GitPath == "" && anchor == "" {
		return o.CredFP
	}
	return archive.Key(fmt.Sprintf("%q", []string{o.GitRef, o.GitPath, anchor}), o.CredFP)
}
