package fetch

import (
	"strings"
)

// The previous release's single-deployment API. The cli still builds these values
// and the live checklist still sets Options.GitHub; both go away once the cli
// sends Options.CodeHosts. Nothing here adds behavior.

// GitHubFamily is the host set of one GitHub deployment in the previous
// release's shape.
//
// Family holds the same origins under the names every kind shares.
type GitHubFamily struct {
	Site    string
	API     string
	Raw     string
	Archive string
	// Enterprise reports a deployment that serves raw content from its own host
	// path instead of a dedicated raw host.
	Enterprise bool
}

// family converts the previous release's host set.
func (g GitHubFamily) family() Family {
	raw := g.Raw
	if g.Enterprise && raw != "" {
		raw += "/raw"
	}
	f := Family{Origin: g.Site, API: g.API}
	if raw != "" {
		f.Raw = []string{raw}
	}
	if g.Archive != "" {
		f.Archive = []string{g.Archive}
	}
	return f
}

// GitHubCredential is the token of one GitHub deployment and where it came from.
//
// Entry carries the same fields for every kind.
type GitHubCredential struct {
	Token  string
	Host   string
	Source string
}

// host returns the declared host, or the default one.
func (c *GitHubCredential) host() string {
	if c == nil || strings.TrimSpace(c.Host) == "" {
		return defaultGitHubHost
	}
	return c.Host
}

// entry is the declaration the credential stands for.
func (c *GitHubCredential) entry() Entry {
	return Entry{Kind: KindGitHub, Base: "https://" + c.host(), Token: c.Token, Source: c.Source}
}

// family returns the host set of one entry.
//
// FamilyMap goes with Options.GitHub.
func (f *Fetcher) family(e Entry) Family {
	if f.FamilyMap != nil && e.Kind == KindGitHub {
		return f.FamilyMap(baseHost(e.Base)).family()
	}
	return familyOf(e)
}
