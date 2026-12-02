package cli

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	cookiespkg "git.jmarkin.ru/jmarkin/agent-tools/jget/internal/cookies"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/session"
)

// Credential sources reported in the envelope.
const (
	credNone     = ""
	credExplicit = "explicit"
	credSession  = "session"
	credSettings = "settings"
	credBrowser  = "browser:"
)

// credentials assembles headers and cookies by precedence: explicit header,
// then the named session, then a settings instance entry, then the browser.
func (a *app) credentials(ctx context.Context, rawURL string, o *fetchOptions) (http.Header, []*http.Cookie, string, error) {
	header := parseHeaders(o.headers)
	explicit := parseCookies(o.cookies)
	if len(explicit) > 0 || header.Get("Cookie") != "" || header.Get("Authorization") != "" {
		return header, explicit, credExplicit, nil
	}
	if a.cfg.Session != "" {
		stored, err := session.New(a.cfg.StateDir).Load(a.cfg.Session)
		if err != nil {
			return nil, nil, credNone, err
		}
		target, err := url.Parse(rawURL)
		if err != nil {
			return nil, nil, credNone, errs.Wrap(errs.Usage, err, "bad URL %q", rawURL)
		}
		return header, toHttpCookies(stored, target), credSession, nil
	}
	if auth, ok := a.settingsAuth(rawURL); ok {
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

// settingsAuth resolves the credential of the URL origin from a settings entry:
// project file first, then the user configuration.
func (a *app) settingsAuth(rawURL string) (instanceAuth, bool) {
	target, err := url.Parse(rawURL)
	if err != nil {
		return instanceAuth{}, false
	}
	return instanceAuthFor(target, a.project.Instances, a.cfg.Confluence.Instances)
}

// githubCredential resolves the GitHub token by precedence: JGET_GITHUB_TOKEN,
// then GITHUB_TOKEN, then the trusted project file, then the user file. The
// environment pair takes its deployment from JGET_GITHUB_HOST.
func (a *app) githubCredential() (*fetch.GitHubCredential, error) {
	if token, source := firstEnvToken(); token != "" {
		host := os.Getenv("JGET_GITHUB_HOST")
		if err := (GitHubConfig{Host: host}).validate(); err != nil {
			return nil, errs.Wrap(errs.Config, err, "bad JGET_GITHUB_HOST")
		}
		return &fetch.GitHubCredential{Token: token, Host: (GitHubConfig{Host: host}).host(), Source: source}, nil
	}
	for _, candidate := range []struct {
		cfg    GitHubConfig
		source string
	}{
		{a.project.GitHub, "project"},
		{a.cfg.GitHub, "user"},
	} {
		if candidate.cfg.Token == "" {
			continue
		}
		return &fetch.GitHubCredential{Token: candidate.cfg.Token, Host: candidate.cfg.host(), Source: candidate.source}, nil
	}
	return nil, nil
}

// githubCredentialFor returns the credential that answers for this URL, or nil
// when the token belongs to another deployment or the URL is not repository
// content: an anonymous read must not claim a credential it never sent.
func (a *app) githubCredentialFor(rawURL string) (*fetch.GitHubCredential, error) {
	gh, err := a.githubCredential()
	if err != nil {
		return nil, err
	}
	if gh == nil || !fetch.GitHubApplies(rawURL, gh) {
		return nil, nil
	}
	return gh, nil
}

// credentialSource names the credential that answered, never its value.
func credentialSource(page string, gh *fetch.GitHubCredential) string {
	if gh != nil && gh.Token != "" {
		return gh.Source
	}
	return page
}

// firstEnvToken returns the first GitHub token the environment names, with the
// variable that supplied it.
func firstEnvToken() (token, source string) {
	for _, key := range []string{"JGET_GITHUB_TOKEN", "GITHUB_TOKEN"} {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value, "env:" + key
		}
	}
	return "", ""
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
