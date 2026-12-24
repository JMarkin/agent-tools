package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/archive"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser/engine"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser/warm"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	cookiespkg "git.jmarkin.ru/jmarkin/agent-tools/jget/internal/cookies"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fingerprint"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/site"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/mdselect"
)

// browserFactory builds the browser renderer. Tests replace it; US7 wires the
// real chromedp one.
var browserFactory func() fetch.Browser

// fetchOptions are the flags of one fetch request.
type fetchOptions struct {
	selection          mdselect.Selector
	gitOnly, routeOnly bool
	gitRef, gitPath    string
	out                string
	rawHTML            bool
	readability        bool
	focus              string
	jsonPath           string
	headers            []string
	cookies            []string
	method             string
	data               string
	form               []string
	multipart          []string
	at                 string
	diff               bool
	contentType        string
}

// fetchCmd fetches one URL.
func (a *app) fetchCmd() *cobra.Command {
	o := &fetchOptions{}
	cmd := &cobra.Command{
		Use:   "fetch <url>",
		Short: "Fetch one URL and print it as markdown",
		Args:  exactlyOne("fetch"),
		// A URL is never a path; file completion would only offer the working dir.
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: a.run(func(cmd *cobra.Command, args []string) error {
			return a.doFetch(cmd.Context(), args[0], o)
		}),
	}
	f := cmd.Flags()
	f.Func("lines", "select rendered lines N, A:B, :B or A:", o.selection.Lines)
	f.Func("section", "select a unique Markdown heading and descendants", o.selection.Heading)
	f.BoolFunc("toc", "list Markdown headings and ranges", o.selection.TOC)
	f.BoolVar(&o.gitOnly, "git-only", false, "require a repository or Gist URL")
	f.BoolVar(&o.routeOnly, "route-only", false, "print git, local or web without fetching")
	f.StringVar(&o.gitRef, "ref", "", "repository ref or Gist revision (requires --git-only)")
	f.StringVar(&o.gitPath, "path", "", "repository path or Gist filename (requires --git-only)")
	f.StringVarP(&o.out, "output", "o", "", "write the payload to a file instead of stdout")
	f.BoolVar(&o.rawHTML, "raw-html", false, "skip markdown conversion")
	f.BoolVar(&o.readability, "readability", false, "force article extraction")
	f.StringArrayVar(&o.headers, "header", nil, "explicit header, repeatable")
	f.StringArrayVar(&o.cookies, "cookie", nil, "explicit cookie as k=v, repeatable")
	f.StringVar(&o.method, "method", http.MethodGet, "request method")
	f.StringVar(&o.data, "data", "", "request body")
	f.StringVar(&o.focus, "focus", "", "keep only the blocks that answer this query")
	f.StringVar(&o.jsonPath, "json-path", "", "select a subtree of a JSON response, e.g. items.0.title")
	f.StringVar(&o.contentType, "content-type", "", "content type of a local body, sniffed when empty")
	f.StringVar(&o.at, "at", "", "serve the stored version closest to this RFC3339 instant")
	f.BoolVar(&o.diff, "diff", false, "show what changed since the previous stored version")
	return cmd
}

func (a *app) printRoute(rawURL string) error {
	target, err := url.Parse(rawURL)
	if err != nil || target.Host == "" || target.User != nil || (target.Scheme != "https" && target.Scheme != "http") {
		return errs.New(errs.Usage, "expected an HTTP(S) URL")
	}
	entries, err := a.codeHosts()
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(a.out, fetch.Route(target, entries))
	return err
}

// doFetch runs one request and writes the payload.
func (a *app) doFetch(ctx context.Context, rawURL string, o *fetchOptions) error {
	if o.selectionConflict(a.cfg) {
		return errs.New(errs.Usage, "selectors require guarded, unfiltered Markdown")
	}
	if !o.gitOnly && (o.gitRef != "" || o.gitPath != "") {
		return errs.New(errs.Usage, "--ref and --path require --git-only")
	}
	if o.routeOnly {
		return a.printRoute(rawURL)
	}
	if _, ok := localPath(rawURL); ok {
		if o.gitOnly {
			return errs.New(errs.Usage, "expected a repository URL")
		}
		return a.doLocal(ctx, rawURL, o)
	}
	a.log.Infof("fetch %s", liblog.URLTarget(rawURL))
	f, err := a.newFetcher()
	if err != nil {
		return err
	}
	res, source, err := a.fetchOne(ctx, f, rawURL, o, a.cfg.MaxTokens)
	if err != nil {
		return err
	}
	res.Envelope.CredentialSource = source
	return a.renderFetch(res.Envelope, o)
}

// fetchOne builds the request options and runs the ladder once.
func (a *app) fetchOne(ctx context.Context, f *fetch.Fetcher, rawURL string, o *fetchOptions, maxTokens int) (fetch.Result, string, error) {
	header, cookies, source, err := a.credentials(ctx, rawURL, o)
	if err != nil {
		return fetch.Result{}, "", err
	}
	a.log.Debugf("credentials: source=%q cookies=%d headers=%d", source, len(cookies), len(header))
	entry, err := a.codeHostEntryFor(rawURL)
	if err != nil {
		return fetch.Result{}, "", err
	}
	entries, err := a.codeHosts()
	if err != nil {
		return fetch.Result{}, "", err
	}
	source = credentialSource(source, entry)
	body, contentType, err := encodeBody(o)
	if err != nil {
		return fetch.Result{}, "", err
	}
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}
	at, err := parseAt(o.at)
	if err != nil {
		return fetch.Result{}, "", err
	}
	res, err := f.Fetch(ctx, fetch.Options{
		GitOnly: o.gitOnly, GitRef: o.gitRef, GitPath: o.gitPath,
		URL:         rawURL,
		Method:      o.method,
		Header:      header,
		Cookies:     cookies,
		Body:        body,
		Readability: o.readability,
		RawHTML:     o.rawHTML,
		Focus:       o.focus,
		JSONPath:    o.jsonPath,
		GuardAction: a.cfg.GuardAction,
		GuardBypass: a.cfg.GuardBypass,
		NoBrowser:   a.cfg.NoBrowser,
		NoVMCookies: a.cfg.NoVMCookies,
		Select:      o.selection.Active(), MaxTokens: o.budget(maxTokens),
		CredFP:    credFingerprintWith(header, cookies, entry),
		CodeHosts: entries,
		MaxBody:   a.cfg.MaxBodyBytes,
		NoCache:   a.cfg.NoCache,
		Refresh:   a.cfg.Refresh,
		Offline:   a.cfg.Offline,
		NoArchive: a.cfg.NoArchive,
		NoRaw:     a.cfg.NoRaw || !a.cfg.ArchiveRaw,
		ArchiveOn: a.cfg.Archive,
		At:        at,
		Diff:      o.diff,
		MaxStale:  a.cfg.MaxStale.Duration,
	})
	if err != nil {
		return fetch.Result{}, source, a.authRefusal(f, rawURL, err)
	}
	return res, source, nil
}

// authRefusal turns a refused Confluence page into a message naming the entry to
// fix; every other host and status keeps the generic message.
func (a *app) authRefusal(f *fetch.Fetcher, rawURL string, err error) error {
	target, perr := url.Parse(rawURL)
	var answer *fetch.StatusError
	if perr != nil || !errors.As(err, &answer) || !refusedStatus(answer.Status) {
		return err
	}
	if provider := f.Sites.Lookup(target); provider == nil || provider.Name() != "confluence" {
		return err
	}
	hint, named := a.entryHint(target)
	if named {
		return errs.New(errs.Network, "confluence authentication failed for %s (http %d): check %s",
			scrubURL(rawURL), answer.Status, hint)
	}
	return errs.New(errs.Network,
		"confluence took %s for a page because of its URL shape (http %d): add %s",
		scrubURL(rawURL), answer.Status, hint)
}

// refusedStatus reports the statuses that mean the instance did not accept the
// credential.
func refusedStatus(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden
}

// entryHint names the settings entry for an origin, or the entry to add. An
// entry label is safe to print: it is never the secret. The second result says
// whether an entry already names the origin.
func (a *app) entryHint(target *url.URL) (string, bool) {
	key := originKey(target)
	if name, ok := entryName(key, a.project.Instances); ok {
		return fmt.Sprintf("the [[confluence.instances]] entry %q in %s", name, a.project.Path), true
	}
	if name, ok := entryName(key, a.cfg.Confluence.Instances); ok {
		return fmt.Sprintf("the [[confluence.instances]] entry %q in %s", name, a.cfgPath), true
	}
	return fmt.Sprintf("the [[confluence.instances]] entry for %s in %s", key, filepath.Join(Tool.Project, Tool.File)), false
}

// localPath resolves an argument to a local body. It accepts "-" for stdin, a
// file:// URL, an existing path, a relative path and a leading "~".
func localPath(raw string) (string, bool) {
	if raw == "-" {
		return "-", true
	}
	if strings.HasPrefix(raw, "file://") {
		u, err := url.Parse(raw)
		if err != nil {
			return "", false
		}
		path := u.Path
		if path == "" {
			path = u.Opaque
		}
		return path, path != ""
	}
	if strings.Contains(raw, "://") {
		return "", false
	}
	expanded := expandHome(raw)
	if _, err := os.Stat(expanded); err != nil {
		return "", false
	}
	return expanded, true
}

// expandHome replaces a leading "~" with the user home directory.
func expandHome(raw string) string {
	if raw != "~" && !strings.HasPrefix(raw, "~/") {
		return raw
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return raw
	}
	return filepath.Join(home, strings.TrimPrefix(raw, "~"))
}

// doLocal extracts a local file or stdin without touching the network.
func (a *app) doLocal(ctx context.Context, raw string, o *fetchOptions) error {
	source, err := a.readLocal(raw, o.contentType)
	if err != nil {
		return err
	}
	f, err := a.newFetcher()
	if err != nil {
		return err
	}
	res, err := f.Local(ctx, fetch.Options{
		GuardAction: a.cfg.GuardAction,
		GuardBypass: a.cfg.GuardBypass,
		Focus:       o.focus,
		JSONPath:    o.jsonPath,
		Readability: o.readability,
		RawHTML:     o.rawHTML,
		Select:      o.selection.Active(), MaxTokens: o.budget(a.cfg.MaxTokens),
	}, source)
	if err != nil {
		return err
	}
	return a.renderFetch(res.Envelope, o)
}

// readLocal loads stdin or a file:// body.
func (a *app) readLocal(raw, contentType string) (fetch.LocalSource, error) {
	parsed, err := fetch.ParseContentType(contentType)
	if err != nil {
		return fetch.LocalSource{}, err
	}
	path, _ := localPath(raw)
	if path == "-" {
		body, err := io.ReadAll(a.in)
		if err != nil {
			return fetch.LocalSource{}, errs.Wrap(errs.Failure, err, "read stdin")
		}
		return fetch.LocalSource{Name: "-", Body: body, ContentType: parsed}, nil
	}
	body, err := os.ReadFile(path) //nolint:gosec // the caller named this file explicitly
	if err != nil {
		wrapped := &errs.Error{Code: errs.Failure, Msg: err.Error()}
		return fetch.LocalSource{}, wrapped.WithHint("check the path; a directory needs a file inside it")
	}
	return fetch.LocalSource{Name: path, Body: body, ContentType: parsed}, nil
}

// encodeBody renders --data, --form or --multipart into a request body.
func encodeBody(o *fetchOptions) (body []byte, contentType string, err error) {
	switch {
	case len(o.multipart) > 0:
		return multipartBody(o.multipart)
	case len(o.form) > 0:
		values := url.Values{}
		for _, pair := range o.form {
			name, value, ok := strings.Cut(pair, "=")
			if !ok {
				continue
			}
			values.Add(name, value)
		}
		return []byte(values.Encode()), "application/x-www-form-urlencoded", nil
	default:
		return []byte(o.data), "", nil
	}
}

// multipartBody renders --multipart pairs as a multipart form.
func multipartBody(pairs []string) (body []byte, contentType string, err error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	for _, pair := range pairs {
		name, value, ok := strings.Cut(pair, "=")
		if !ok {
			continue
		}
		field, err := writer.CreateFormField(name)
		if err != nil {
			return nil, "", errs.Wrap(errs.Failure, err, "build multipart body")
		}
		if _, err := field.Write([]byte(value)); err != nil {
			return nil, "", errs.Wrap(errs.Failure, err, "build multipart body")
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", errs.Wrap(errs.Failure, err, "build multipart body")
	}
	return buf.Bytes(), writer.FormDataContentType(), nil
}

// newFetcher builds the ladder from the resolved configuration.
func (a *app) newFetcher() (*fetch.Fetcher, error) {
	c, err := a.httpClient()
	if err != nil {
		return nil, err
	}
	f := &fetch.Fetcher{
		Client:  c,
		Log:     a.log,
		Archive: archive.New(a.cfg.ArchiveDir),
		Sites: site.New(
			site.X{}, site.Reddit{}, site.HackerNews{}, site.GitHub{}, site.Wikipedia{},
			site.StackOverflow{}, site.Substack{}, site.LinkedIn{}, site.Instagram{}, site.Mastodon{},
			site.NewConfluence(confluenceInstances(a.project.Instances, a.cfg.Confluence.Instances)),
		),
	}
	if a.cfg.NoBrowser {
		return f, nil
	}
	if browserFactory != nil {
		f.Browser = browserFactory()
		return f, nil
	}
	renderer, err := a.browser()
	if err != nil {
		// A missing engine only removes the last rung, it is not a failure.
		a.diag.Notice("warn", "%s", err)
		return f, nil
	}
	f.Browser = renderer
	return f, nil
}

// confluenceInstances is the set of origins the settings name as Confluence
// instances, project entries first.
func confluenceInstances(groups ...[]InstanceEntry) []site.Instance {
	out := make([]site.Instance, 0, len(groups))
	for _, group := range groups {
		for _, entry := range group {
			out = append(out, site.Instance{Origin: entry.URL})
		}
	}
	return out
}

// browser builds the renderer from the resolved configuration. The warm machine
// wins when this host can run one; everything else still lives in engine.Decide.
func (a *app) browser() (*browser.Renderer, error) {
	if r := a.warmRenderer(); r != nil {
		return r, nil
	}
	in := engine.Input{
		NoBrowser:     a.cfg.NoBrowser,
		CDPURL:        a.cfg.CDPURL,
		BrowserPath:   a.cfg.BrowserPath,
		Remaining:     a.cfg.Timeout.Duration,
		InjectCookies: !a.cfg.NoVMCookies,
		PortAlloc:     engine.FreePort,
	}
	if in.CDPURL == "" && in.BrowserPath == "" {
		artifact, err := a.artifact()
		if err != nil {
			return nil, err
		}
		in.Artifact = artifact
	}
	decided, err := engine.Decide(in)
	if err != nil {
		return nil, err
	}
	switch decided.Mode {
	case engine.ModeAttach:
		return &browser.Renderer{CDPURL: decided.CDPURL, Timeout: a.cfg.Timeout.Duration}, nil
	case engine.ModeLocal:
		return &browser.Renderer{Path: decided.ExecPath, Timeout: a.cfg.Timeout.Duration}, nil
	case engine.ModeMachine:
		return &browser.Renderer{Artifact: decided.Artifact.Path, HostPort: decided.HostPort, Timeout: a.renderTimeout()}, nil
	default:
		return nil, errs.New(errs.Unreadable, "no render engine configured").
			WithHint("pass --cdp-url or --browser-path, or build the engine artifact")
	}
}

// warmRenderer returns a renderer driven by the warm machine, or nil when this
// host, this run or this configuration cannot use one.
func (a *app) warmRenderer() *browser.Renderer {
	if a.cfg.CDPURL != "" || a.cfg.BrowserPath != "" || a.cfg.NoWarmEngine {
		return nil
	}
	w, err := a.warmEngine()
	if err != nil {
		return nil
	}
	return &browser.Renderer{Timeout: a.renderTimeout(), Launcher: w.Start}
}

// warmEngine prepares the long-lived machine: it needs smolvm and KVM, not the
// packed artifact, which is only the offline and per-render fallback.
func (a *app) warmEngine() (browser.Warm, error) {
	if a.warmFactory != nil {
		return a.warmFactory()
	}
	if err := engine.Preflight(exec.LookPath, kvmPresent, runtime.GOOS); err != nil {
		return browser.Warm{}, engine.Unavailable(err)
	}
	artifact, _ := a.artifact()
	return browser.Warm{
		Identity:   warm.Identity{Name: warm.MachineName, Image: kitesurfDigest, Ref: kitesurfRef},
		Artifact:   artifact.Path,
		Dir:        filepath.Join(a.cfg.StateDir, "engine"),
		Idle:       a.cfg.EngineIdle.Duration,
		BootBudget: engine.DefaultBootBudget,
		Log:        a.engineLog(),
	}, nil
}

// engineLog carries the warm machine's info lines, and only with --verbose: the
// fetch output contract does not grow a line because a machine was reused.
func (a *app) engineLog() io.Writer {
	if !a.cfg.Verbose {
		return nil
	}
	return a.errOut
}

// renderTimeout gives a machine render the engine's own egress window first: the
// engine answers "egress timeout" after 25s, so jget must outlast it, or every
// slow page becomes a jget-level timeout with no engine diagnosis.
func (a *app) renderTimeout() time.Duration {
	const engineEgress = 35 * time.Second
	if a.cfg.Timeout.Duration > engineEgress {
		return a.cfg.Timeout.Duration
	}
	return engineEgress
}

// artifact resolves the engine image and checks the preconditions a machine
// needs, so a broken host fails before any process starts.
func (a *app) artifact() (engine.Artifact, error) {
	exe, _ := os.Executable()
	found, err := engine.Resolve(a.cfg.KitesurfArtifact, filepath.Join(libconfig.CacheDir(), "jget"), exe)
	if err != nil {
		return engine.Artifact{}, err
	}
	if err := engine.Preflight(exec.LookPath, kvmPresent, runtime.GOOS); err != nil {
		return engine.Artifact{}, err
	}
	return found, nil
}

// kvmPresent reports whether the host can run a microVM.
func kvmPresent() bool {
	_, err := os.Stat("/dev/kvm")
	return err == nil
}

// renderCookies drops the request cookies the operator opted out of injecting.
func (a *app) renderCookies(cookies []*http.Cookie) []*http.Cookie {
	if a.cfg.NoVMCookies {
		return nil
	}
	return cookies
}

// guard builds the SSRF guard, trusting the origins the owner declared: a
// [[code_hosts]] entry is the explicit statement that its address may be private.
// The list holds only the entries the run resolved, so a silent configuration
// exempts nothing.
func (a *app) guard() (*client.Guard, error) {
	guard, err := client.NewGuard(a.cfg.SSRFAllowPrivate, a.cfg.SSRFAllowlist)
	if err != nil {
		return nil, err
	}
	entries, err := a.codeHosts()
	if err != nil {
		return nil, err
	}
	bases := make([]string, 0, len(entries))
	for _, entry := range entries {
		bases = append(bases, entry.Base)
	}
	guard.AllowOrigins(bases)
	return guard, nil
}

// httpClient builds the guarded HTTP client.
func (a *app) httpClient() (*client.Client, error) {
	guard, err := a.guard()
	if err != nil {
		return nil, err
	}
	profile, err := fingerprint.NewCache(a.cfg.StateDir).Profile(fingerprint.BrowserChrome)
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "select a browser profile")
	}
	c, err := client.New(client.Options{
		Timeout:     a.cfg.Timeout.Duration,
		MaxBody:     a.cfg.MaxBodyBytes,
		Retries:     1,
		Proxy:       a.cfg.Proxy,
		Impersonate: !a.cfg.NoImpersonate,
		HTTP3:       a.cfg.HTTP3 && !a.cfg.NoImpersonate,
		Profile:     &profile,
		Guard:       guard,
		Log:         a.log,
	})
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "build the http client")
	}
	return c, nil
}

// render writes the envelope in the configured format and reports warnings on
// stderr.
func (a *app) render(env output.Envelope, dest string) error {
	return a.writeEnvelope(env, dest, false)
}
func (a *app) writeEnvelope(env output.Envelope, dest string, selected bool) error {
	for _, warning := range env.Warnings {
		a.diag.Notice("warn", "%s", warning)
	}
	var buf bytes.Buffer
	var err error
	switch a.cfg.Format {
	case "json":
		err = output.WriteJSON(&buf, env)
	case "jsonl":
		err = output.WriteJSONLines(&buf, []output.Envelope{env})
	default:
		err = output.WriteMarkdown(&buf, env, a.cfg.Meta)
	}
	if err != nil {
		return errs.Wrap(errs.Failure, err, "render output")
	}
	if dest != "" {
		if selected {
			return writeSelection(dest, a.cfg.ArchiveDir, buf.Bytes())
		}
		if err := os.WriteFile(dest, buf.Bytes(), 0o600); err != nil {
			return errs.Wrap(errs.Failure, err, "write %s", dest)
		}
		return nil
	}
	if _, err := a.out.Write(buf.Bytes()); err != nil {
		return errs.Wrap(errs.Failure, err, "write output")
	}
	return nil
}

// parseAt parses the --at instant.
func parseAt(raw string) (*time.Time, error) {
	if raw == "" {
		return nil, nil
	}
	at, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, errs.Wrap(errs.Usage, err, "bad --at %q, want RFC3339", raw)
	}
	return &at, nil
}

func credFingerprint(header http.Header, cookies []*http.Cookie) string {
	names := make([]string, 0, len(cookies)+4)
	for _, c := range cookies {
		names = append(names, c.Name)
	}
	for _, raw := range header.Values("Cookie") {
		for _, pair := range strings.Split(raw, ";") {
			name, _, ok := strings.Cut(strings.TrimSpace(pair), "=")
			if ok {
				names = append(names, name)
			}
		}
	}
	authorization := header.Get("Authorization")
	if scheme := authScheme(authorization); scheme != "" {
		names = append(names, scheme)
	}
	return cookiespkg.Fingerprint(names, valueHash(authorization)...)
}

// credFingerprintWith adds the code-host token to the header and cookie
// fingerprint, so a token read never reuses an anonymous version. The token value
// alone is hashed: the kind keeps deployments apart, and the scheme names no
// secret, so folding it in would only split one credential into two entries.
func credFingerprintWith(header http.Header, cookies []*http.Cookie, entry *fetch.Entry) string {
	base := credFingerprint(header, cookies)
	if entry == nil || entry.Token == "" {
		return base
	}
	return cookiespkg.Fingerprint([]string{base, string(entry.Kind)}, valueHash(entry.Token)...)
}

// valueHash keeps two credentials apart without carrying either of them: 12 hex
// characters identify a value well enough and reconstruct nothing.
func valueHash(value string) []string {
	if value == "" {
		return nil
	}
	sum := sha256.Sum256([]byte(value))
	return []string{hex.EncodeToString(sum[:])[:12]}
}

// authScheme extracts the scheme token of an Authorization header.
func authScheme(value string) string {
	scheme, _, ok := strings.Cut(strings.TrimSpace(value), " ")
	if !ok {
		return ""
	}
	return strings.ToLower(scheme)
}

// parseHeaders turns "K: v" pairs into a header map.
func parseHeaders(pairs []string) http.Header {
	h := make(http.Header, len(pairs))
	for _, pair := range pairs {
		name, value, ok := strings.Cut(pair, ":")
		if !ok {
			continue
		}
		h.Add(strings.TrimSpace(name), strings.TrimSpace(value))
	}
	return h
}

// parseCookies turns "k=v" pairs into cookies.
func parseCookies(pairs []string) []*http.Cookie {
	out := make([]*http.Cookie, 0, len(pairs))
	for _, pair := range pairs {
		name, value, ok := strings.Cut(pair, "=")
		if !ok {
			continue
		}
		//nolint:gosec // the caller supplies the value and duplicates are allowed
		out = append(out, &http.Cookie{Name: strings.TrimSpace(name), Value: strings.TrimSpace(value)})
	}
	return out
}
