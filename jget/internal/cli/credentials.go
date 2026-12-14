package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	cookiespkg "git.jmarkin.ru/jmarkin/agent-tools/jget/internal/cookies"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/session"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

// Credential sources reported in the envelope.
const (
	credNone     = ""
	credExplicit = "explicit"
	credSession  = "session"
	credSettings = "settings"
	credBrowser  = "browser:"
)

// Labels a code-host token carries: the file it came from, the previous
// release's section, or the environment variable that supplied it.
const (
	credProject = "project"
	credUser    = "user"
	credCompat  = "[github]"
	envSource   = "env:"
)

// vendor names the well-known variable of a vendor's own deployment. forgejo and
// gitea have no vendor origin, so only a declared entry names their credential.
type vendor struct{ host, variable string }

var vendors = map[fetch.Kind]vendor{
	fetch.KindGitHub: {host: "github.com", variable: "GITHUB_TOKEN"},
	fetch.KindGitLab: {host: "gitlab.com", variable: "GITLAB_TOKEN"},
}

// codeHostDecl is one declared entry before its token resolves. Where the
// declaration came from is what labels the token it ends up with.
type codeHostDecl struct {
	entry fetch.Entry
	// origin is credProject, credUser or credCompat.
	origin string
	// label names the declaration in a warning, never its token.
	label string
	// compat marks the [github] section and JGET_GITHUB_HOST: a GHES declaration.
	compat bool
	// trusted follows the file supplying the token, not the winning host declaration.
	trusted bool
	// envTrusted follows the origin declaration, independently of the token's source.
	envTrusted bool
}

// credentials assembles headers and cookies by precedence: explicit header,
// then the named session, then a settings instance entry, then the browser.
func (a *app) credentials(ctx context.Context, rawURL string, o *fetchOptions) (headers http.Header, cookies []*http.Cookie, source string, err error) {
	a.log.Infof("credential resolution started")
	defer func() { a.logCredentialOutcome(source, err) }()
	header := parseHeaders(o.headers)
	explicit := parseCookies(o.cookies)
	if len(explicit) > 0 || header.Get("Cookie") != "" || header.Get("Authorization") != "" {
		return header, explicit, credExplicit, nil
	}
	if cookies, done, err := a.sessionCookies(rawURL); done {
		if err != nil {
			return nil, nil, credNone, err
		}
		return header, cookies, credSession, nil
	}
	auth, ok, err := a.settingsAuth(rawURL)
	if err != nil {
		return nil, nil, credNone, err
	}
	if ok {
		header.Set("Authorization", auth.header)
		return header, nil, credSettings, nil
	}
	if a.cfg.Cookies == "none" {
		return header, nil, credNone, nil
	}
	loaded, browser := a.browserCookies(ctx, rawURL)
	if len(loaded) == 0 {
		return header, nil, credNone, nil
	}
	return header, loaded, credBrowser + browser, nil
}

func (a *app) logCredentialOutcome(source string, err error) {
	switch {
	case err != nil:
		a.log.Infof("credential resolution failed")
	case source == credNone:
		a.log.Infof("credential resolution missed")
	default:
		a.log.Infof("credential resolution succeeded")
	}
	switch source {
	case credExplicit, credSession, credSettings:
		a.log.Debugf("credential source=%s", source)
	default:
		if strings.HasPrefix(source, credBrowser) {
			a.log.Debugf("credential source=browser")
		}
	}
}

// settingsAuth resolves the credential of the URL origin from a settings entry:
// project file first, then the user configuration. A project file that the trust
// gate refused contributes no entries, so its references never resolve.
func (a *app) settingsAuth(rawURL string) (instanceAuth, bool, error) {
	target, err := url.Parse(rawURL)
	if err != nil {
		return instanceAuth{}, false, nil
	}
	a.log.Debugf("instance credential policy: project trusted=%t", a.project.Trusted)
	return instanceAuthFor(target, a.project.Instances, a.project.Trusted,
		a.cfg.Confluence.Instances, a.refOptions)
}

// sessionCookies loads the named session's jar for this origin. done reports
// that a session is configured, so its failure is the run's failure.
func (a *app) sessionCookies(rawURL string) ([]*http.Cookie, bool, error) {
	if a.cfg.Session == "" {
		return nil, false, nil
	}
	stored, err := session.New(a.cfg.StateDir).Load(a.cfg.Session)
	if err != nil {
		return nil, true, err
	}
	target, err := url.Parse(rawURL)
	if err != nil {
		// The parse error echoes the URL, which may carry a pasted token.
		return nil, true, errs.New(errs.Usage, "bad URL %q", scrubURL(rawURL))
	}
	return toHttpCookies(stored, target), true, nil
}

// refOptions builds the reference resolver for one file's trust level: a trusted
// file may read the keyring and a vault, a discovered one may not.
func (a *app) refOptions(trusted bool) ref.Options {
	return ref.Options{
		Trusted: trusted,
		Keyring: secret.Chain,
		Vaults:  a.cfg.Vault.backends(trusted),
		Token:   func() (string, error) { return a.cfg.Vault.token(secret.Chain) },
	}
}

type codeHostToken struct {
	trusted  bool
	resolved bool
	err      error
}

// codeHosts caches declarations without expanding references, keeping guards offline.
func (a *app) codeHosts() ([]fetch.Entry, error) {
	a.hostsMu.Lock()
	defer a.hostsMu.Unlock()
	a.hostsOnce.Do(func() { a.hosts, a.hostsErr = a.resolveCodeHosts() })
	return append([]fetch.Entry(nil), a.hosts...), a.hostsErr
}

// resolveCodeHosts keeps the first origin and selects its token without source I/O.
func (a *app) resolveCodeHosts() ([]fetch.Entry, error) {
	decls, err := a.codeHostDecls()
	if err != nil {
		return nil, err
	}
	return a.resolveCodeHostDecls(decls)
}

func (a *app) resolveCodeHostDecls(decls []codeHostDecl) ([]fetch.Entry, error) {
	kept := make([]codeHostDecl, 0, len(decls))
	first := make(map[string]codeHostDecl, len(decls))
	for _, decl := range decls {
		key := originOf(decl.entry.Base)
		if winner, seen := first[key]; seen {
			a.diag.Notice("warn", "code host %s is declared more than once, %s wins and %s is ignored",
				decl.entry.Base, winner.label, decl.label)
			continue
		}
		first[key] = decl
		kept = append(kept, decl)
	}
	ambiguous := a.ambiguousKinds(kept)
	out := make([]fetch.Entry, 0, len(kept))
	a.hostTokens = make(map[string]codeHostToken, len(kept))
	for _, decl := range kept {
		// The dropped duplicates still answer for a token: a project entry that
		// names a host and a user entry that carries its secret is one deployment.
		entry, trusted := resolveCodeHost(decl, decls, ambiguous)
		a.hostTokens[originOf(entry.Base)] = codeHostToken{trusted: trusted}
		out = append(out, entry)
	}
	return out, nil
}

// expandCodeHost resolves a reference in a declared token. A token that came from
// the environment is already a value, so only a declaration in a file is read.
func (a *app) expandCodeHost(entry fetch.Entry, options ref.Options) (fetch.Entry, error) {
	if entry.Token == "" || strings.HasPrefix(entry.Source, envSource) {
		return entry, nil
	}
	a.log.Infof("code host credential resolution started")
	a.log.Debugf("credential policy: trusted=%t", options.Trusted)
	if source, err := ref.SourceOf(entry.Token); err == nil {
		a.log.Debugf("credential reference source=%s", source)
	}
	token, err := ref.Expand("code_hosts.token", entry.Token, options)
	if err != nil {
		a.log.Infof("code host credential resolution failed")
		return fetch.Entry{}, err
	}
	a.log.Infof("code host credential resolution succeeded")
	entry.Token = token
	return entry, nil
}

// ambiguousKinds names the kinds with more than one declared deployment. The
// kind variable would hand one secret to all of them, which FR-007 forbids, so
// each entry needs a name; the run says once which kind it skipped.
func (a *app) ambiguousKinds(kept []codeHostDecl) map[fetch.Kind]bool {
	counts := make(map[fetch.Kind]int, len(kept))
	for _, decl := range kept {
		counts[decl.entry.Kind]++
	}
	ambiguous := make(map[fetch.Kind]bool)
	for _, decl := range kept {
		kind := decl.entry.Kind
		if counts[kind] < 2 || ambiguous[kind] {
			continue
		}
		ambiguous[kind] = true
		variable := libconfig.EnvName(Tool, string(kind), "TOKEN")
		if strings.TrimSpace(os.Getenv(variable)) == "" {
			continue
		}
		a.diag.Notice("warn", "%s is ignored: %d %s code hosts are declared, so each entry needs a name",
			variable, counts[kind], kind)
	}
	return ambiguous
}

// codeHostDecls reads the declarations in precedence order: the [github] section
// first, then the project file's entries, then the user's. A silent section is no
// declaration and stays out, so it cannot shadow or shadow-warn a github.com
// entry written in code_hosts.
func (a *app) codeHostDecls() ([]codeHostDecl, error) {
	decls := make([]codeHostDecl, 0, 1+len(a.project.CodeHosts)+len(a.cfg.CodeHosts))
	if a.compatDeclared() {
		compat, envTrusted, err := a.githubEntry()
		if err != nil {
			return nil, err
		}
		trusted := strings.TrimSpace(a.project.GitHub.Token) == "" || a.project.Trusted
		decls = append(decls, codeHostDecl{entry: compat, origin: credCompat,
			label: "the [github] section", compat: true, trusted: trusted, envTrusted: envTrusted})
	}
	for _, group := range []struct {
		entries []CodeHostEntry
		origin  string
		file    string
		trusted bool
	}{
		{a.project.CodeHosts, credProject, "the project file", a.project.Trusted},
		{a.cfg.CodeHosts, credUser, "the user config", true},
	} {
		for i, declared := range group.entries {
			entry, err := declared.entry()
			label := fmt.Sprintf("code_hosts entry %d of %s", i+1, group.file)
			if err != nil {
				return nil, errs.Wrap(errs.Usage, err, "%s", label)
			}
			decls = append(decls, codeHostDecl{entry: entry, origin: group.origin, label: label, trusted: group.trusted, envTrusted: group.trusted})
		}
	}
	return decls, nil
}

// compatDeclared reports whether the previous release's section or variables say
// anything: a token, a host, or the environment that pairs them.
func (a *app) compatDeclared() bool {
	for _, section := range []GitHubConfig{a.project.GitHub, a.cfg.GitHub} {
		if strings.TrimSpace(section.Token) != "" || strings.TrimSpace(section.Host) != "" {
			return true
		}
	}
	for _, key := range []string{"JGET_GITHUB_HOST", "JGET_GITHUB_TOKEN", "GITHUB_TOKEN"} {
		if strings.TrimSpace(os.Getenv(key)) != "" {
			return true
		}
	}
	return false
}

// githubEntry reads the previous release's section as one github entry, whose
// origin JGET_GITHUB_HOST or the section itself declares.
func (a *app) githubEntry() (fetch.Entry, bool, error) {
	host, trusted, err := a.githubHost()
	if err != nil {
		return fetch.Entry{}, false, err
	}
	entry := fetch.Entry{Kind: fetch.KindGitHub, Base: "https://" + host}
	for _, section := range []GitHubConfig{a.project.GitHub, a.cfg.GitHub} {
		if token := strings.TrimSpace(section.Token); token != "" {
			entry.Token, entry.Source = token, credCompat
			break
		}
	}
	return entry, trusted, nil
}

// githubHost resolves the deployment the github entry stands for. The host of
// the section that carries the token wins, so a token never answers for a
// deployment another section declared.
func (a *app) githubHost() (host string, trusted bool, err error) {
	if host := strings.TrimSpace(os.Getenv("JGET_GITHUB_HOST")); host != "" {
		if err := (GitHubConfig{Host: host}).validate(); err != nil {
			return "", false, errs.Wrap(errs.Config, err, "bad JGET_GITHUB_HOST")
		}
		return strings.ToLower(host), true, nil
	}
	section, trusted := a.githubHostSection()
	if err := section.validate(); err != nil {
		return "", false, err
	}
	return section.host(), trusted, nil
}

func (a *app) githubHostSection() (GitHubConfig, bool) {
	sections := []GitHubConfig{a.project.GitHub, a.cfg.GitHub}
	for i, section := range sections {
		if strings.TrimSpace(section.Token) != "" {
			return section, i != 0 || a.project.Trusted
		}
	}
	// A host-only section still declares a deployment before its token is added.
	for i, section := range sections {
		if strings.TrimSpace(section.Host) != "" {
			return section, i != 0 || a.project.Trusted
		}
	}
	return GitHubConfig{}, true
}

// resolveCodeHost fills one declaration's token and source label, in the
// documented order: named variable, kind variable, the vendor's own variable,
// then a token the project or the user file declares for the same kind and origin.
func resolveCodeHost(decl codeHostDecl, decls []codeHostDecl, ambiguous map[fetch.Kind]bool) (fetch.Entry, bool) {
	entry := decl.entry
	for _, peer := range decls {
		if !peer.envTrusted || peer.entry.Kind != entry.Kind || originOf(peer.entry.Base) != originOf(entry.Base) {
			continue
		}
		if token, source := declaredEnv(peer, ambiguous); token != "" {
			entry.Token, entry.Source = token, source
			return entry, true
		}
	}
	for _, label := range []string{credCompat, credProject, credUser} {
		if source, ok := declaredToken(entry, label, decls); ok {
			entry.Token, entry.Source = source.entry.Token, label
			return entry, source.trusted
		}
	}
	return entry, decl.trusted
}

// declaredToken returns the token a file declares for one kind and origin: a
// token belonging to another host never answers here.
func declaredToken(entry fetch.Entry, label string, decls []codeHostDecl) (codeHostDecl, bool) {
	origin := originOf(entry.Base)
	for _, peer := range decls {
		if peer.origin != label || peer.entry.Token == "" {
			continue
		}
		if peer.entry.Kind == entry.Kind && originOf(peer.entry.Base) == origin {
			return peer, true
		}
	}
	return codeHostDecl{}, false
}

// declaredEnv returns the token an environment variable names for a declaration,
// with the variable that supplied it. An ambiguous kind variable answers for no
// entry at all.
func declaredEnv(decl codeHostDecl, ambiguous map[fetch.Kind]bool) (token, source string) {
	names := make([]string, 0, 3)
	if decl.entry.Name != "" {
		names = append(names, libconfig.EnvName(Tool, decl.entry.Name, "TOKEN"))
	}
	if !ambiguous[decl.entry.Kind] {
		names = append(names, libconfig.EnvName(Tool, string(decl.entry.Kind), "TOKEN"))
	}
	if variable := vendorVariable(decl); variable != "" {
		names = append(names, variable)
	}
	for _, name := range names {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return value, envSource + name
		}
	}
	return "", ""
}

// vendorVariable names the vendor's own variable of a declaration. A self-hosted
// deployment has none unless the environment paired the variable with its host
// through JGET_<KIND>_HOST, so a GITHUB_TOKEN exported for github.com never
// answers for a corporate GHES host.
func vendorVariable(decl codeHostDecl) string {
	known, ok := vendors[decl.entry.Kind]
	if !ok {
		return ""
	}
	if baseHost(decl.entry.Base) == known.host {
		return known.variable
	}
	if decl.compat && strings.TrimSpace(os.Getenv(libconfig.EnvName(Tool, string(decl.entry.Kind), "HOST"))) != "" {
		return known.variable
	}
	return ""
}

// baseHost strips the scheme from an entry base.
func baseHost(base string) string {
	host := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(base)), "https://")
	return strings.TrimSuffix(host, "/")
}

// codeHostEntryFor returns the entry that answers for this URL, or nil when no
// declared host claims it: a page keeps the page path and an anonymous read must
// not claim a credential it never sent.
func (a *app) codeHostEntryFor(rawURL string) (*fetch.Entry, error) {
	if _, err := a.codeHosts(); err != nil {
		return nil, err
	}
	a.hostsMu.Lock()
	defer a.hostsMu.Unlock()
	target, err := url.Parse(rawURL)
	if err != nil {
		return nil, nil
	}
	entry, _, ok := fetch.Parse(target, a.hosts)
	if !ok {
		return nil, nil
	}
	key := originOf(entry.Base)
	state := a.hostTokens[key]
	if state.err != nil {
		return nil, state.err
	}
	if !state.resolved {
		entry, err = a.expandCodeHost(entry, a.refOptions(state.trusted))
		state.resolved, state.err = true, err
		a.hostTokens[key] = state
		if err != nil {
			return nil, err
		}
		for i := range a.hosts {
			if originOf(a.hosts[i].Base) == key {
				a.hosts[i] = entry
				break
			}
		}
	}
	return &entry, nil
}

// scrubURL drops the userinfo and the query of a URL before it reaches a
// message, where a pasted token would otherwise travel.
func scrubURL(raw string) string {
	target, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return scrubRaw(raw)
	}
	target.User = nil
	target.RawQuery, target.ForceQuery = "", false
	target.Fragment = ""
	return target.String()
}

// scrubRaw removes the userinfo and the query of a URL that does not parse.
func scrubRaw(raw string) string {
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		scheme, rest = "", raw
	}
	if at := strings.IndexByte(rest, '@'); at >= 0 {
		rest = rest[at+1:]
	}
	if query := strings.IndexAny(rest, "?#"); query >= 0 {
		rest = rest[:query]
	}
	if scheme == "" {
		return rest
	}
	return scheme + "://" + rest
}

// credentialSource names the credential that answered, never its value.
func credentialSource(page string, entry *fetch.Entry) string {
	if entry != nil && entry.Token != "" {
		return entry.Source
	}
	return page
}

// browserCookies reads a browser profile and reports its warnings.
func (a *app) browserCookies(ctx context.Context, rawURL string) (cookies []*http.Cookie, browser string) {
	source, err := cookieLoader(ctx, cookiespkg.Options{
		URL:            rawURL,
		Browser:        a.cfg.Cookies,
		Timeout:        a.cfg.Timeout.Duration,
		FirefoxProfile: a.cfg.FirefoxProfile,
	})
	if err != nil {
		// A browser that will not open is a warning, not a failed fetch.
		a.diag.Notice("warn", "cookie read failed: %s", err)
		return nil, ""
	}
	failed := make([]string, 0, len(source.Warnings))
	for _, warning := range source.Warnings {
		if missingBrowser(warning) {
			continue // every uninstalled browser reports a missing store
		}
		if !storeUnreadable(warning) {
			a.diag.Notice("warn", "%s", warning)
			continue
		}
		failed = append(failed, failureSummary(warning))
		a.diag.Notice("info", "%s", failed[len(failed)-1])
	}
	cookies = source.RequestCookies()
	if len(failed) > 0 && len(cookies) == 0 {
		a.diag.Notice("warn", "no browser cookies available: %s", strings.Join(failed, "; "))
	}
	return cookies, source.Browser
}

// cookieLoader reads browser cookies; tests replace it.
var cookieLoader = cookiespkg.LoadGuarded

// unreadablePhrases lists the sweetcookie phrases for a store the OS or the
// browser refused to open. That is the environment talking, so it is info, not
// a warning about a broken profile.
var unreadablePhrases = []string{
	"read failed", "failed to read", "failed to open", "failed to copy",
	"operation not permitted", "permission denied", "locked", "snapshot",
}

// storeUnreadable reports whether a warning is a per-browser read failure.
func storeUnreadable(warning string) bool {
	lower := strings.ToLower(warning)
	for _, phrase := range unreadablePhrases {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

// failureSummary turns a sweetcookie warning into "Safari read failed (reason)".
func failureSummary(warning string) string {
	parts := strings.Split(strings.TrimPrefix(warning, "sweetcookie: "), ": ")
	if len(parts) < 2 {
		return strings.TrimPrefix(warning, "sweetcookie: ")
	}
	return parts[0] + " (" + parts[len(parts)-1] + ")"
}

// missingBrowser reports a warning about a browser this host cannot read: absent,
// or a store the platform never has (sweetcookie's Safari stub on Linux).
func missingBrowser(warning string) bool {
	lower := strings.ToLower(warning)
	return strings.Contains(lower, "not found") || strings.Contains(lower, "macos only")
}

// toHttpCookies converts the stored cookies that belong to the target host.
// A jar is scoped by name only on disk, so the filter lives here.
func toHttpCookies(stored []session.StoredCookie, target *url.URL) []*http.Cookie {
	out := make([]*http.Cookie, 0, len(stored))
	for _, c := range stored {
		if !cookieMatches(c, target) {
			continue
		}
		//nolint:gosec // attributes come from the stored jar, not from us
		out = append(out, &http.Cookie{
			Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path,
			Secure: c.Secure, HttpOnly: c.HTTPOnly, Expires: expiry(c.Expires),
		})
	}
	return out
}

// cookieMatches reports whether a stored cookie is in scope for the target.
func cookieMatches(c session.StoredCookie, target *url.URL) bool {
	if c.Secure && target.Scheme != "https" {
		return false
	}
	host := strings.ToLower(target.Hostname())
	domain := strings.ToLower(strings.TrimPrefix(c.Domain, "."))
	if domain == "" {
		return false // a jar without a domain cannot be scoped safely
	}
	if host != domain && !strings.HasSuffix(host, "."+domain) {
		return false
	}
	path := c.Path
	if path == "" {
		path = "/"
	}
	requestPath := target.Path
	if requestPath == "" {
		requestPath = "/"
	}
	return strings.HasPrefix(requestPath, path)
}

// expiry dereferences an optional time.
func expiry(at *time.Time) time.Time {
	if at == nil {
		return time.Time{}
	}
	return *at
}
