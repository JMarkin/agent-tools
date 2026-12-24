// Package fetch runs the ladder: native markdown, static extraction, browser.
package fetch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/archive"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content/dispatch"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content/embedded"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content/html"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content/pdf"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content/quality"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/guard"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/site"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/textcap"
)

// Browser renders a page and returns its HTML. A real chromedp renderer and a
// test fake both satisfy it. Cookies reach the engine session before the first
// navigation; an empty slice renders signed out.
type Browser interface {
	Render(ctx context.Context, target string, cookies []*http.Cookie) ([]byte, error)
}

// Options is one fetch request.
type Options struct {
	GitOnly         bool
	GitRef, GitPath string
	git             *gitRequest
	URL             string
	Method          string
	Header          http.Header
	Cookies         []*http.Cookie
	Body            []byte
	Readability     bool
	RawHTML         bool
	Focus           string
	JSONPath        string
	NoBrowser       bool
	// NoVMCookies keeps the resolved cookies out of the engine session while
	// the static path still sends them: the opt-out is about the VM only.
	NoVMCookies bool
	MaxTokens   int
	GuardAction string
	GuardBypass bool
	Select      bool

	CredFP                      string
	NoCache, Refresh, Offline   bool
	NoArchive, NoRaw, ArchiveOn bool
	At                          *time.Time
	Diff                        bool
	MaxStale                    time.Duration
	// CodeHosts declares the deployments this run may read; the first entry that
	// claims a URL reads it. An empty list reads no repository content.
	CodeHosts []Entry
	// GitHub carries the token of the GitHub family the URL belongs to, or nil.
	//
	// Deprecated: CodeHosts replaces it; kept until the cli sends the list.
	GitHub *GitHubCredential
	// MaxBody limits each repository body and the summed payload; 0 uses the default.
	MaxBody int64
}

// Result is the extracted document plus the envelope fields.
type Result struct {
	Document content.Document
	Envelope output.Envelope
}

// Fetcher runs the ladder against one client and one archive.
type Fetcher struct {
	scan    func([]byte, string, string) (guard.Result, error)
	Client  *client.Client
	Browser Browser
	Sites   *site.Registry
	Archive *archive.Archive
	Now     func() time.Time
	// FamilyMap overrides the built-in GitHub host map; nil uses it. A fixture
	// server plays a code host through it until it declares an entry instead.
	FamilyMap func(host string) GitHubFamily
	Log       liblog.Logger
}

// Fetch performs one request, answers from the archive when it may, and stores
// what it learns.
func (f *Fetcher) Fetch(ctx context.Context, o Options) (Result, error) {
	if err := f.prepareGit(&o); err != nil {
		return Result{}, err
	}
	if o.At != nil || o.Diff {
		return f.historical(o)
	}
	plan, err := f.plan(o)
	if err != nil {
		return Result{}, err
	}
	if plan != nil {
		f.Log.Infof("cache plan %s for %s", plan.action, liblog.URLTarget(o.URL))
		switch plan.action {
		case archive.ServeFresh:
			return f.serveStored(plan, plan.stored, cacheState(o, output.CacheFresh), o)
		case archive.ServeStale:
			return f.serveStored(plan, plan.stored, cacheState(o, output.CacheStale), o)
		case archive.OfflineMiss, archive.OfflineStale:
			return Result{}, offlineRefusal(plan.action, o)
		}
	}
	return f.fetchAndStore(ctx, o, plan)
}

func (f *Fetcher) fetchAndStore(ctx context.Context, o Options, plan *cachePlan) (Result, error) {
	res, mode, resp, err := f.network(ctx, o, plan)
	if err != nil {
		return Result{}, err
	}
	if mode == "" {
		return res, nil // the network answered the cache question itself
	}
	return f.store(plan, res, mode, resp, o)
}

// offlineRefusal names why an offline fetch could not serve a stored version.
func offlineRefusal(action archive.Action, o Options) error {
	if action == archive.OfflineStale {
		return errs.New(errs.CacheMiss, "stored version of %s is older than --max-stale (%s)", o.URL, o.MaxStale.String()).
			WithHint("pass --max-stale 24h (or set JGET_MAX_STALE) to serve stored versions without a request")
	}
	return errs.New(errs.CacheMiss, "no usable stored version of %s", o.URL).
		WithHint("drop --offline to reach the network once")
}

// network performs the request and the extraction.
func (f *Fetcher) network(ctx context.Context, o Options, plan *cachePlan) (Result, string, *client.Response, error) {
	target, err := url.Parse(o.URL)
	if err != nil {
		return Result{}, "", nil, errs.Wrap(errs.Usage, err, "bad URL %q", o.URL)
	}
	start := f.now()
	if res, mode, resp, ok, err := f.codehost(ctx, target, o, start); ok {
		return res, mode, resp, err
	}
	resp, err := f.Client.Do(ctx, &client.Request{
		Method:  o.Method,
		URL:     target,
		Header:  requestHeaders(o, plan),
		Cookies: o.Cookies,
		Body:    o.Body,
	})
	if err != nil {
		return Result{}, "", nil, err
	}
	if res, ok, err := f.notModified(resp, plan, o); ok {
		return res, "", resp, err
	}
	if resp.Status < 200 || resp.Status > 299 {
		return Result{}, "", nil, statusError(resp.Status, target)
	}
	doc, mode, err := f.extract(ctx, resp, o)
	if err != nil {
		return Result{}, "", nil, err
	}
	report, err := f.scanBody(doc, resp.Body, o)
	if err != nil {
		return Result{}, "", nil, err
	}
	doc.Markdown = report.Markdown
	return f.result(doc, mode, resp, o, start, report.Report), mode, resp, nil
}

// codehost runs the repository path for a URL one entry claims, reporting false
// when no entry claims it: the caller then keeps the page path.
func (f *Fetcher) codehost(ctx context.Context, target *url.URL, o Options, start time.Time) (res Result, mode string, resp *client.Response, handled bool, err error) {
	if o.git == nil {
		return Result{}, "", nil, false, nil
	}
	h, entry, link := o.git.host, o.git.entry, o.git.link
	f.Log.Debugf("code host %s claims %s", entry.Kind, liblog.URLTarget(o.URL))
	policy := http.Header{}
	request := f.codeHostGet(h, entry)
	get := func(ctx context.Context, u *url.URL, accept string) (*client.Response, error) {
		r, err := request(ctx, u, accept)
		if r != nil {
			mergePolicy(policy, r.Header)
		}
		return r, err
	}
	rev, err := h.Resolve(ctx, entry, link, get)
	if err != nil {
		return Result{}, "", nil, true, err
	}
	doc, resp, err := h.Read(ctx, entry, link, rev, get, o.MaxBody)
	if err != nil {
		return Result{}, "", resp, true, err
	}
	report, err := f.scanBody(doc, sourceOf(doc, resp), o)
	if err != nil {
		return Result{}, "", resp, true, err
	}
	doc.Markdown = report.Markdown
	if resp != nil {
		resp.FinalURL = target
		if resp.Header == nil {
			resp.Header = http.Header{}
		}
		mergePolicy(resp.Header, policy)
	}
	res = f.result(doc, output.ModeProvider, resp, o, start, report.Report)
	res.Envelope.Git = doc.Meta
	return res, output.ModeProvider, resp, true, nil
}

// claim reports the host implementation that claims the URL, the entry it belongs
// to and the link it parsed.
func (f *Fetcher) claim(target *url.URL, o Options) (host, Entry, Link, bool) {
	for _, entry := range f.codeHostEntries(target, o) {
		h, ok := f.HostFor(entry.Kind)
		if !ok {
			continue
		}
		if link, ok := h.Parse(target, f.family(entry)); ok {
			return h, entry, link, true
		}
	}
	return nil, Entry{}, Link{}, false
}

// Anonymous defaults must not participate in credential selection or private-IP exemptions.
var publicCodeHosts = []Entry{
	{Kind: KindGitHub, Base: "https://" + defaultGitHubHost},
	{Kind: KindGitLab, Base: "https://gitlab.com"},
	{Kind: KindForgejo, Base: "https://codeberg.org"},
}

func (f *Fetcher) codeHostEntries(target *url.URL, o Options) []Entry {
	entries := make([]Entry, 0, len(o.CodeHosts)+2+len(publicCodeHosts))
	if o.GitHub != nil {
		entries = append(entries, o.GitHub.entry())
	}
	entries = append(entries, o.CodeHosts...)
	// deprecated: the fixture host map stands for one deployment at the target
	// host, which is how a test server plays a code host until it declares one.
	if f.FamilyMap != nil && target != nil {
		entries = append(entries, Entry{Kind: KindGitHub, Base: "https://" + strings.ToLower(target.Host)})
	}
	for _, public := range publicCodeHosts {
		if !slices.ContainsFunc(entries, func(e Entry) bool { return strings.EqualFold(baseHost(e.Base), baseHost(public.Base)) }) {
			entries = append(entries, public)
		}
	}
	return entries
}

// sourceOf returns the markup the guard reads: the payload, not the rendered
// document, so a listing's names are scanned as they arrived.
func sourceOf(doc content.Document, resp *client.Response) []byte {
	if resp != nil {
		return resp.Body
	}
	return doc.SourceMarkup
}

// StatusError is a non-2xx answer. It is reachable through errors.As, so the
// caller can tell a refused credential from a missing page.
type StatusError struct {
	Status int
	URL    *url.URL
	inner  *errs.Error
}

// Error implements error.
func (e *StatusError) Error() string { return e.inner.Error() }

// Unwrap exposes the network error that carries the exit code and the hint.
func (e *StatusError) Unwrap() error { return e.inner }

// statusError reports a non-2xx answer with the documented generic message.
func statusError(status int, target *url.URL) *StatusError {
	return &StatusError{Status: status, URL: target, inner: errs.New(errs.Network, "http %d from %s", status, target.Host).
		WithHint("check the URL, the session and the server status")}
}

// scanBody runs both guards unless the caller audited a bypass. A provider that
// converted its own markup hands that markup to the DOM pass, not the response.
func (f *Fetcher) scanBody(doc content.Document, body []byte, o Options) (guard.Result, error) {
	if o.GuardBypass {
		if o.Select {
			return guard.Result{}, errs.New(errs.Usage, "selectors require guards")
		}
		return guard.Result{Markdown: doc.Markdown}, nil
	}
	scanner := f.scan
	if scanner == nil {
		scanner = guard.Scan
	}
	res, err := scanner(body, doc.Markdown, o.action())
	if err != nil || len(doc.SourceMarkup) == 0 || bytes.Equal(doc.SourceMarkup, body) {
		return res, err
	}
	next, err := scanner(doc.SourceMarkup, res.Markdown, o.action())
	if err != nil {
		return guard.Result{}, err
	}
	mergeGuard(&next.Report, res.Report)
	return next, nil
}

func mergeGuard(dst *output.GuardReport, src output.GuardReport) {
	dst.Ingest = append(dst.Ingest, src.Ingest...)
	dst.Yara = append(dst.Yara, src.Yara...)
}

func (o Options) action() string {
	if o.GuardAction == "" {
		return guard.ActionRedact
	}
	return o.GuardAction
}

func (o Options) session() string {
	if len(o.Header) == 0 && len(o.Cookies) == 0 {
		return ""
	}
	h := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(o.Header)) {
		fmt.Fprintf(h, "%q=%q;", name, o.Header[name])
	}
	for _, c := range o.Cookies {
		fmt.Fprintf(h, "%q=%q;", c.Name, c.Value)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func stampSelection(m *archive.Meta, body string, o Options) {
	m.Session = o.session()
	m.SelectionProof = ""
	if o.GuardBypass || o.RawHTML || o.Focus != "" || o.JSONPath != "" || m.ResolvedMode == output.ModeRaw {
		return
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s %s %t %t %q %q %q\n", guard.Revision(), o.action(), o.Readability, m.Truncated, m.ResolvedMode, m.Credentials, m.URL)
	h.Write([]byte(m.Session))
	if err := json.NewEncoder(h).Encode(m.Guard); err != nil {
		return
	}
	h.Write([]byte(body))
	m.SelectionProof = hex.EncodeToString(h.Sum(nil))
}

// store decides whether the fresh result is written and what is served.
func (f *Fetcher) store(plan *cachePlan, res Result, mode string, resp *client.Response, o Options) (Result, error) {
	f.Log.Debugf("store %s mode=%s no_raw=%t", liblog.URLTarget(o.URL), mode, o.NoRaw)
	state := cacheState(o, output.CacheMiss)
	if plan == nil {
		res.Envelope.Cache = state
		return res, nil
	}
	res.Envelope.Cache = state
	if len(res.Envelope.Warnings) == 0 {
		res.Envelope.Warnings = res.Document.Warnings
	}
	// The archive holds the whole rendition; --max-tokens shapes the response only.
	full := res.Document.Markdown
	meta := metaFrom(res.Envelope, mode, resp, o, f.now())
	meta.MarkdownBytes, meta.Tokens, meta.Truncated = len(full), textcap.Tokens(full), resp.Truncated
	stampSelection(&meta, full, o)
	if !f.canStore(o) || meta.Freshness.NoStore {
		return res, nil
	}
	if weaker(plan.baseline, mode, full) {
		return res, nil
	}
	if kept, ok := f.keepStronger(plan, mode, full, o); ok {
		if o.Select {
			mergeGuard(kept.Envelope.Guard, meta.Guard)
		}
		return kept, nil
	}
	if served, ok := f.revalidateIdentical(plan, meta, full, o); ok {
		return served, nil
	}
	if _, err := f.Archive.Append(plan.entry, archive.Fetch{Meta: meta, Markdown: []byte(full), Raw: rawBody(resp, o)}); err != nil {
		res.Envelope.Warnings = append(res.Envelope.Warnings, "archive write failed: "+err.Error())
	}
	return res, nil
}

// requestHeaders clones the caller headers and adds the validators of a
// revalidation.
func requestHeaders(o Options, plan *cachePlan) http.Header {
	header := cloneHeader(o.Header)
	if plan == nil || plan.action != archive.Revalidate {
		return header
	}
	for name, values := range plan.headers {
		header[name] = values
	}
	return header
}

// notModified reports whether the response answered a conditional request.
func (f *Fetcher) notModified(resp *client.Response, plan *cachePlan, o Options) (Result, bool, error) {
	if resp.Status != http.StatusNotModified || plan == nil || plan.stored == nil {
		return Result{}, false, nil
	}
	if fresh := freshnessOf(resp.Header); fresh.NoStore || fresh.Private && !plan.stored.Meta.Freshness.Private {
		res, err := f.serveStored(plan, plan.stored, output.CacheRevalidated, o)
		return res, true, err
	}
	res, err := f.revalidated(plan, f.now().UTC().Truncate(time.Millisecond), o)
	return res, true, err
}

// revalidated serves the stored version once the network confirmed it is
// current, moving only validated_at.
func (f *Fetcher) revalidated(plan *cachePlan, at time.Time, o Options) (Result, error) {
	if err := f.Archive.Touch(plan.entry, *plan.stored, at); err != nil {
		return Result{}, err
	}
	validated := *plan.stored
	validated.Meta.ValidatedAt = at
	return f.serveStored(plan, &validated, output.CacheRevalidated, o)
}

func weaker(b *archive.Version, mode, body string) bool {
	return b != nil && (!archive.Supersedes(mode, b) || strings.TrimSpace(body) == "" && b.Meta.MarkdownBytes > 0)
}

// keepStronger serves the stored version when the fresh one ranks lower or holds no text.
func (f *Fetcher) keepStronger(plan *cachePlan, mode, markdown string, o Options) (Result, bool) {
	if plan.stored == nil {
		return Result{}, false
	}
	empty := strings.TrimSpace(markdown) == "" && plan.stored.Meta.MarkdownBytes > 0
	if !empty && archive.Supersedes(mode, plan.stored) {
		return Result{}, false
	}
	kept, err := f.serveStored(plan, plan.stored, output.CacheFresh, o)
	if err != nil {
		return Result{}, false
	}
	reason := "ranks lower"
	switch {
	case empty && archive.Supersedes(mode, plan.stored):
		reason = "is empty and ranks lower"
	case empty:
		reason = "is empty"
	}
	kept.Envelope.Warnings = append(kept.Envelope.Warnings,
		"kept the stored "+plan.stored.Meta.ResolvedMode+" version: the new "+mode+" result "+reason)
	return kept, true
}

// revalidateIdentical bumps validated_at when the network returned the stored
// rendition instead of a new one.
func (f *Fetcher) revalidateIdentical(plan *cachePlan, meta archive.Meta, markdown string, o Options) (Result, bool) {
	if o.Select && (plan.stored == nil || meta.SelectionProof == "" || plan.stored.Meta.SelectionProof != meta.SelectionProof) {
		return Result{}, false
	}
	if !f.sameRendition(plan, meta, markdown) {
		return Result{}, false
	}
	served, err := f.revalidated(plan, meta.ValidatedAt, o)
	if err != nil {
		return Result{}, false
	}
	return served, true
}

// rawBody returns the body to store, honoring --no-raw.
func rawBody(resp *client.Response, o Options) []byte {
	if o.NoRaw {
		return nil
	}
	return resp.Body
}

// sameRendition reports whether the network returned what the archive already
// holds: the same markdown on a revalidation, else the same body when the
// server offered no validators.
func (f *Fetcher) sameRendition(plan *cachePlan, meta archive.Meta, markdown string) bool {
	if plan.stored == nil || !maps.Equal(plan.stored.Meta.Git, meta.Git) {
		return false
	}
	if plan.action == archive.Revalidate {
		stored, err := f.Archive.Markdown(plan.entry, plan.stored.Name)
		return err == nil && string(stored) == markdown
	}
	if meta.BodySHA256 == "" || meta.Validators.ETag != "" || meta.Validators.LastModified != "" {
		return false
	}
	return plan.stored.Meta.BodySHA256 == meta.BodySHA256
}

// canStore reports whether this run may write to the archive.
func (f *Fetcher) canStore(o Options) bool {
	return f.Archive != nil && !o.NoArchive && o.ArchiveOn
}

// cacheState maps the run mode to the reported cache state.
func cacheState(o Options, fallback string) string {
	if o.NoCache {
		return output.CacheBypass
	}
	if o.Offline && fallback != "" {
		return output.CacheOffline
	}
	return fallback
}

// extract applies --json-path, then routes the body to its extraction path.
func (f *Fetcher) extract(ctx context.Context, resp *client.Response, o Options) (content.Document, string, error) {
	if o.JSONPath != "" {
		doc, ok, err := selectJSON(resp.Body, o.JSONPath)
		if err != nil {
			return content.Document{}, "", err
		}
		if ok {
			return doc, output.ModeStatic, nil
		}
	}
	doc, mode, err := f.route(ctx, resp, o)
	if err == nil && o.JSONPath != "" {
		doc.Warnings = append(doc.Warnings, "--json-path ignored: the response body is not JSON")
	}
	return doc, mode, err
}

// route dispatches a body to the extraction rung that fits its type.
func (f *Fetcher) route(ctx context.Context, resp *client.Response, o Options) (content.Document, string, error) {
	ct := resp.Header.Get("Content-Type")
	switch {
	case dispatch.IsMarkdown(ct):
		doc := content.Document{Markdown: string(resp.Body), Classification: content.ClassContent}
		return doc, output.ModeMarkdown, nil
	case o.RawHTML:
		return content.Document{Markdown: string(resp.Body)}, output.ModeRaw, nil
	}
	kind := dispatch.KindOf(ct)
	if strings.TrimSpace(ct) == "" {
		kind = dispatch.KindOfBody(resp.Body)
	}
	switch kind {
	case dispatch.HTML:
		return f.extractHTML(ctx, resp, o)
	case dispatch.JSON:
		doc := content.Document{Markdown: fenceJSON(resp.Body), Classification: content.ClassContent}
		return doc, output.ModeStatic, nil
	case dispatch.PDF:
		text, err := pdf.Text(resp.Body)
		if err != nil {
			return content.Document{}, "", err
		}
		doc := content.Document{Markdown: text, Classification: content.ClassContent}
		return doc, output.ModeStatic, nil
	case dispatch.Plain:
		doc := content.Document{Markdown: string(resp.Body), Classification: content.ClassContent}
		return doc, output.ModeStatic, nil
	default:
		return content.Document{Markdown: string(resp.Body)}, output.ModeRaw, nil
	}
}

// extractHTML runs the provider rung, then static extraction, then the
// embedded payload, then the browser. Escalation happens only when the quality
// gate rejects the previous rung.
func (f *Fetcher) extractHTML(ctx context.Context, resp *client.Response, o Options) (content.Document, string, error) {
	doc, ok, err := f.provider(ctx, resp, o)
	if err != nil {
		return content.Document{}, "", err
	}
	if ok {
		return doc, output.ModeProvider, nil
	}
	doc, err = html.Convert(resp.Body, html.Options{BaseURL: resp.FinalURL, Readability: o.Readability, Focus: o.Focus})
	if err != nil {
		return content.Document{}, "", err
	}
	verdict := quality.Classify(quality.Input{Status: resp.Status, Document: doc, HTML: resp.Body})
	doc.Classification = verdict.Class
	f.Log.Debugf("extract %s: class=%s", liblog.URLTarget(o.URL), verdict.Class)
	if !content.Rejected(verdict.Class) {
		return doc, output.ModeStatic, nil
	}
	if embeddedDoc, ok := f.embedded(resp); ok {
		return embeddedDoc, output.ModeEmbedded, nil
	}
	if o.NoBrowser || f.Browser == nil {
		if verdict.Class == content.ClassChallenge {
			return content.Document{}, "", errs.New(errs.Blocked, "the server answered with a challenge and escalation is unavailable").
				WithHint("drop --no-browser, or pass --browser-path or --cdp-url")
		}
		return content.Document{}, "", errs.New(errs.Unreadable, "the page is %s and rendering is unavailable", verdict.Class).
			WithHint("drop --no-browser, or pass --browser-path or --cdp-url")
	}
	f.Log.Infof("browser escalation for %s (class=%s)", liblog.URLTarget(o.URL), verdict.Class)
	return f.browserEscalation(ctx, resp, o, doc)
}

// browserEscalation renders the page and accepts the result only when it
// classifies better than the static one.
func (f *Fetcher) browserEscalation(ctx context.Context, resp *client.Response, o Options, doc content.Document) (content.Document, string, error) {
	cookies := o.Cookies
	if o.NoVMCookies {
		cookies = nil
	}
	rendered, err := f.Browser.Render(ctx, o.URL, cookies)
	if err != nil {
		f.Log.Debugf("browser render for %s failed: %T", liblog.URLTarget(o.URL), err)
		doc.Warnings = append(doc.Warnings, "browser render failed: "+err.Error())
		return doc, output.ModeStatic, nil
	}
	if line, ok := EngineError(rendered); ok {
		doc.Warnings = append(doc.Warnings, "engine returned an error page: "+line)
		return doc, output.ModeStatic, nil
	}
	browserDoc, err := html.Convert(rendered, html.Options{BaseURL: resp.FinalURL, Readability: o.Readability, Focus: o.Focus})
	if err != nil {
		doc.Warnings = append(doc.Warnings, "browser html unusable: "+err.Error())
		return doc, output.ModeStatic, nil
	}
	browserVerdict := quality.Classify(quality.Input{Status: resp.Status, Document: browserDoc, HTML: rendered})
	browserDoc.Classification = browserVerdict.Class
	if content.Rejected(browserVerdict.Class) {
		doc.Warnings = append(doc.Warnings, "browser render did not improve classification")
		return doc, output.ModeStatic, nil
	}
	f.Log.Infof("browser render for %s improved class to %s", liblog.URLTarget(o.URL), browserVerdict.Class)
	browserDoc.Warnings = append(browserDoc.Warnings, doc.Warnings...)
	browserDoc.SourceMarkup = rendered
	return browserDoc, output.ModeBrowser, nil
}

// provider runs the site provider for this URL, reporting whether it produced
// an accepted document, and failing the fetch when the provider refused it.
func (f *Fetcher) provider(ctx context.Context, resp *client.Response, o Options) (content.Document, bool, error) {
	if f.Sites == nil || f.Sites.Lookup(resp.FinalURL) == nil {
		return content.Document{}, false, nil
	}
	doc, err := f.Sites.Extract(ctx, resp.Body, resp.FinalURL, f.getter(resp.FinalURL, o, resp.Header))
	if err != nil {
		return content.Document{}, false, err
	}
	verdict := quality.Classify(quality.Input{Status: resp.Status, Document: doc, HTML: resp.Body})
	doc.Classification = verdict.Class
	if content.Rejected(verdict.Class) {
		return content.Document{}, false, nil
	}
	return doc, true, nil
}

// getter builds the second-request getter of one fetch: the page request's
// headers and cookies, a JSON accept, and never another origin than the page's
// on the request or on any redirect hop, so a page cannot aim a credential
// elsewhere.
func (f *Fetcher) getter(page *url.URL, o Options, parent ...http.Header) site.Getter {
	return func(ctx context.Context, u *url.URL) ([]byte, int, error) {
		if !sameOrigin(u, page) {
			return nil, 0, errs.New(errs.Network, "refusing to send the credential of %s to %s", page.Host, u.Host)
		}
		header := cloneHeader(o.Header)
		header.Set("Accept", "application/json")
		resp, err := f.Client.Do(ctx, &client.Request{
			Method:   http.MethodGet,
			URL:      u,
			Header:   header,
			Cookies:  o.Cookies,
			Redirect: sameOriginAs(page),
		})
		if err != nil {
			return nil, 0, err
		}
		if len(parent) > 0 {
			mergePolicy(parent[0], resp.Header)
		}
		return resp.Body, resp.Status, nil
	}
}

func mergePolicy(dst, src http.Header) {
	policy := freshnessOf(src)
	if policy.NoStore {
		dst.Add("Cache-Control", "no-store")
	}
	if policy.Private {
		dst.Add("Cache-Control", "private")
	}
}

// sameOriginAs reports a redirect hop that leaves the page origin, so the
// credential is not re-attached and the request never leaves.
func sameOriginAs(page *url.URL) func(*url.URL) error {
	return func(to *url.URL) error {
		if sameOrigin(to, page) {
			return nil
		}
		return errs.New(errs.Network, "refusing to follow a redirect of %s to %s", page.Host, to.Host)
	}
}

// sameOrigin reports whether two URLs name the same origin, which is what a
// credential is glued to.
func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && originHost(a) == originHost(b)
}

// originHost is the lowercased host with an explicit port.
func originHost(u *url.URL) string {
	port := u.Port()
	switch {
	case port != "":
		return strings.ToLower(u.Hostname()) + ":" + port
	case strings.EqualFold(u.Scheme, "https"):
		return strings.ToLower(u.Hostname()) + ":443"
	case strings.EqualFold(u.Scheme, "http"):
		return strings.ToLower(u.Hostname()) + ":80"
	default:
		return strings.ToLower(u.Hostname())
	}
}

// embedded mines an inline payload when the static result was rejected.
func (f *Fetcher) embedded(resp *client.Response) (content.Document, bool) {
	doc, err := embedded.Extract(resp.Body)
	if err != nil {
		return content.Document{}, false
	}
	verdict := quality.Classify(quality.Input{Status: resp.Status, Document: doc})
	doc.Classification = verdict.Class
	if content.Rejected(verdict.Class) {
		return content.Document{}, false
	}
	return doc, true
}

// result assembles the envelope from the document and the response.
func (f *Fetcher) result(doc content.Document, mode string, resp *client.Response, o Options, start time.Time, report output.GuardReport) Result {
	full := doc.Markdown
	markdown := full
	truncated := false
	if o.MaxTokens > 0 {
		markdown, truncated = output.Truncate(full, o.MaxTokens)
	}
	doc.Markdown = full
	var byline *string
	if doc.Byline != "" {
		value := doc.Byline
		byline = &value
	}
	provider := doc.Provider
	if provider == "" {
		provider = "generic"
	}
	env := output.Envelope{
		Schema:         output.Schema,
		URL:            o.URL,
		FinalURL:       urlString(resp.FinalURL),
		Status:         resp.Status,
		ContentType:    resp.Header.Get("Content-Type"),
		ResolvedMode:   mode,
		Provider:       provider,
		Classification: doc.Classification,
		Title:          doc.Title,
		Byline:         byline,
		Markdown:       markdown,
		Tokens:         textcap.Tokens(markdown),
		Truncated:      truncated || resp.Truncated,
		Warnings:       doc.Warnings,
		Guard:          &report,
		FetchedAt:      f.now().UTC().Truncate(time.Millisecond),
		ElapsedMS:      f.now().Sub(start).Milliseconds(),
	}
	if resp.Truncated {
		env.Warnings = append(env.Warnings, fmt.Sprintf("body capped at %d bytes", len(resp.Body)))
	}
	return Result{Document: doc, Envelope: env}
}

// metaFrom renders the commit record of one stored version.
func metaFrom(env output.Envelope, mode string, resp *client.Response, o Options, now time.Time) archive.Meta {
	fresh := freshnessOf(resp.Header)
	raw := resp.Body
	sum := sha256.Sum256(raw)
	meta := archive.Meta{
		Git:            env.Git,
		Schema:         output.Schema,
		URL:            env.URL,
		FinalURL:       env.FinalURL,
		FetchedAt:      env.FetchedAt,
		ValidatedAt:    now.UTC().Truncate(time.Millisecond),
		Status:         env.Status,
		ContentType:    env.ContentType,
		ResolvedMode:   mode,
		Provider:       env.Provider,
		Title:          env.Title,
		Classification: env.Classification,
		QualityRank:    archive.Rank(mode),
		Credentials:    creds(o.CredFP),
		Validators:     archive.Validators{ETag: resp.Header.Get("ETag"), LastModified: resp.Header.Get("Last-Modified")},
		Freshness:      fresh,
		Vary:           resp.Header.Values("Vary"),
		BodySHA256:     hex.EncodeToString(sum[:]),
		HasRawBody:     !o.NoRaw,
		MarkdownBytes:  len(env.Markdown),
		Tokens:         env.Tokens,
		Truncated:      env.Truncated,
		Warnings:       env.Warnings,
		ElapsedMS:      env.ElapsedMS,
	}
	if env.Guard != nil {
		meta.Guard = *env.Guard
	}
	return meta
}

// creds normalises an empty credential fingerprint.
func creds(credFP string) string {
	if credFP == "" {
		return "anon"
	}
	return credFP
}

// cloneHeader copies caller headers so conditionals can be added.
func cloneHeader(h http.Header) http.Header {
	out := make(http.Header, len(h)+2)
	for k, v := range h {
		out[k] = append([]string(nil), v...)
	}
	return out
}

// fenceJSON wraps a JSON body in a fenced code block when it parses, else
// passes it through.
func fenceJSON(body []byte) string {
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		return string(body)
	}
	pretty, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return string(body)
	}
	return "```json\n" + string(pretty) + "\n```"
}

// selectJSON returns the fenced subtree at expr. ok is false when the body is
// not JSON at all; a JSON body without that path is a usage error.
func selectJSON(body []byte, expr string) (doc content.Document, ok bool, err error) {
	var root any
	if unmarshalErr := json.Unmarshal(body, &root); unmarshalErr != nil {
		return content.Document{}, false, nil
	}
	value, found := lookupPath(root, expr)
	if !found {
		return content.Document{}, false, errs.New(errs.Usage, "json path %q not found", expr).
			WithHint("a dotted path with array indexes selects a subtree, e.g. items.0.title")
	}
	pretty, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return content.Document{}, false, errs.Wrap(errs.Failure, err, "render json path %q", expr)
	}
	markdown := "```json\n" + string(pretty) + "\n```"
	return content.Document{Markdown: markdown, Classification: content.ClassContent}, true, nil
}

// lookupPath walks a dotted path of object keys and zero-based array indexes.
func lookupPath(root any, expr string) (any, bool) {
	current := root
	for _, segment := range strings.Split(expr, ".") {
		switch node := current.(type) {
		case map[string]any:
			next, ok := node[segment]
			if !ok {
				return nil, false
			}
			current = next
		case []any:
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(node) {
				return nil, false
			}
			current = node[index]
		default:
			return nil, false
		}
	}
	return current, true
}

// urlString renders a URL, empty when nil.
func urlString(u *url.URL) string {
	if u == nil {
		return ""
	}
	return u.String()
}

// now reports the clock.
func (f *Fetcher) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

// EngineError reports whether the engine answered with its own error text
// instead of a page, and returns that line. The engine answers with a tiny
// document wrapping one line ("<html><body><pre>kitesurf: egress timeout after
// 25000ms</pre></body></html>"), so a short body holding that marker is the
// signal; an agent must not receive it as content.
func EngineError(body []byte) (string, bool) {
	s := strings.TrimSpace(string(body))
	if s == "" || len(s) > 1000 {
		return "", false
	}
	lower := strings.ToLower(s)
	if !strings.HasPrefix(lower, "kitesurf:") && !strings.Contains(lower, "egress timeout") {
		return "", false
	}
	line := strings.TrimSpace(stripTags(s))
	if len(line) > 120 {
		line = line[:120]
	}
	return line, true
}

// stripTags drops markup so the warning carries the engine's sentence, not the
// wrapper the engine chose to answer with.
func stripTags(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return b.String()
}
