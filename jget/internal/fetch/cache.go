package fetch

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/archive"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/textcap"
)

// cachePlan is the archive decision taken before the network.
type cachePlan struct {
	entry    archive.Entry
	baseline *archive.Version
	stored   *archive.Version
	action   archive.Action
	headers  http.Header
}

// plan reads the newest stored version and decides what to do.
func (f *Fetcher) plan(o Options) (*cachePlan, error) {
	if f.Archive == nil || o.NoCache {
		if o.Select && o.Offline {
			return nil, errs.New(errs.Usage, "offline selection requires the archive")
		}
		return nil, nil
	}
	entry, err := archive.Derive(f.Archive.Root, o.URL, o.cacheIdentity())
	if err != nil {
		return nil, err
	}
	versions, err := f.Archive.Versions(entry)
	if err != nil {
		return nil, err
	}
	newest := archive.Newest(versions)
	p := &cachePlan{entry: entry, stored: newest}
	if err := f.checkCandidate(p, o); err != nil {
		return nil, err
	}
	newest = p.stored
	if newest != nil {
		p.headers = archive.ConditionalHeaders(newest.Meta)
	}
	p.action = archive.Evaluate(newest, archive.Policy{
		CredFP:   o.CredFP,
		Now:      f.now(),
		MaxStale: o.MaxStale,
		Offline:  o.Offline,
		Refresh:  o.Refresh,
	})
	return p, nil
}

func (f *Fetcher) checkCandidate(p *cachePlan, o Options) error {
	v := p.stored
	if o.JSONPath != "" || v == nil || (v.Meta.Git != nil) != (o.git != nil) || !sameSession(v.Meta, o) {
		p.stored = nil
		return nil
	}
	if !o.Select {
		return nil
	}
	if !eligible(v.Meta, o) {
		p.stored = nil
		return nil
	}
	if _, err := f.storedBody(p.entry, v, o); err != nil {
		if o.Offline {
			return err
		}
		p.baseline = &archive.Version{Meta: archive.Meta{QualityRank: v.Meta.QualityRank, MarkdownBytes: v.Meta.MarkdownBytes}}
		p.stored = nil
	}
	return nil
}

func sameSession(m archive.Meta, o Options) bool {
	if m.Session == "" && m.SelectionProof == "" {
		return true
	}
	return m.Session == o.session()
}

func eligible(m archive.Meta, o Options) bool {
	return m.Credentials == creds(o.CredFP) && !m.Freshness.NoStore && sameSession(m, o)
}

func (f *Fetcher) storedBody(entry archive.Entry, v *archive.Version, o Options) ([]byte, error) {
	if !sameSession(v.Meta, o) || o.Select && !eligible(v.Meta, o) {
		return nil, errs.New(errs.CacheMiss, "no matching stored version")
	}
	body, err := f.Archive.Markdown(entry, v.Name)
	if o.Select {
		m := v.Meta
		stampSelection(&m, string(body), o)
		if err != nil || m.SelectionProof == "" || m.SelectionProof != v.Meta.SelectionProof {
			return nil, errs.New(errs.Blocked, "unverified archive version; fetch online")
		}
	}
	return body, err
}

// serveStored renders a result from a stored version, applying the caller's
// token cap to the stored body.
func (f *Fetcher) serveStored(plan *cachePlan, v *archive.Version, cache string, o Options) (Result, error) {
	if v == nil {
		return Result{}, errs.New(errs.CacheMiss, "no stored version")
	}
	stored, err := f.storedBody(plan.entry, v, o)
	if err != nil {
		return Result{}, err
	}
	markdown := string(stored)
	truncated := v.Meta.Truncated
	if o.MaxTokens > 0 {
		capped, cut := output.Truncate(markdown, o.MaxTokens)
		markdown, truncated = capped, cut || truncated
	}
	meta := v.Meta
	guard := meta.Guard
	env := output.Envelope{
		Git:            meta.Git,
		Schema:         output.Schema,
		URL:            meta.URL,
		FinalURL:       meta.FinalURL,
		Status:         meta.Status,
		ContentType:    meta.ContentType,
		ResolvedMode:   meta.ResolvedMode,
		Provider:       meta.Provider,
		Classification: meta.Classification,
		Title:          storedTitle(meta, markdown),
		Markdown:       markdown,
		Tokens:         textcap.Tokens(markdown),
		Truncated:      truncated,
		Cache:          cache,
		Warnings:       meta.Warnings,
		Guard:          &guard,
		FetchedAt:      meta.FetchedAt,
		ElapsedMS:      meta.ElapsedMS,
	}
	// A stored cut leaves no marker in the payload, so the served text looks complete.
	if meta.Truncated && o.MaxTokens <= 0 {
		env.Warnings = append(append([]string(nil), meta.Warnings...),
			"stored version is shorter than the page; --refresh re-renders it")
	}
	if o.JSONPath != "" {
		env.Warnings = append([]string{"--json-path ignored: a stored version cannot be re-sliced"}, env.Warnings...)
	}
	doc := content.Document{
		Meta:           meta.Git,
		Title:          env.Title,
		Markdown:       env.Markdown,
		Provider:       meta.Provider,
		Classification: meta.Classification,
		Warnings:       meta.Warnings,
	}
	return Result{Document: doc, Envelope: env}, nil
}

// historical answers --at and --diff from the archive without the network.
func (f *Fetcher) historical(o Options) (Result, error) {
	if f.Archive == nil {
		return Result{}, errs.New(errs.Usage, "--at and --diff need the archive").
			WithHint("drop --no-cache or point JGET_ARCHIVE_DIR at an archive")
	}
	entry, err := archive.Derive(f.Archive.Root, o.URL, o.cacheIdentity())
	if err != nil {
		return Result{}, err
	}
	versions, err := f.Archive.Versions(entry)
	if err != nil {
		return Result{}, err
	}
	versions = slices.DeleteFunc(versions, func(v archive.Version) bool {
		return (v.Meta.Git != nil) != (o.git != nil) || !o.Select && !sameSession(v.Meta, o)
	})
	if len(versions) == 0 {
		return Result{}, errs.New(errs.CacheMiss, "no stored versions of %s", o.URL)
	}
	plan := &cachePlan{entry: entry}
	if o.At != nil {
		return f.serveAt(plan, versions, *o.At, o)
	}
	return f.serveDiff(plan, versions, o)
}

// serveAt renders the version closest to the requested instant.
func (f *Fetcher) serveAt(plan *cachePlan, versions []archive.Version, at time.Time, o Options) (Result, error) {
	best := versions[0]
	bestDelta := absDuration(best.Meta.FetchedAt.Sub(at))
	for _, v := range versions[1:] {
		if delta := absDuration(v.Meta.FetchedAt.Sub(at)); delta < bestDelta {
			best, bestDelta = v, delta
		}
	}
	res, err := f.serveStored(plan, &best, output.CacheFresh, o)
	if err != nil {
		return Result{}, err
	}
	res.Envelope.Warnings = append(res.Envelope.Warnings,
		"served the version of "+best.Meta.FetchedAt.Format(time.RFC3339)+" for --at")
	return res, nil
}

// serveDiff renders the change between the two newest versions.
func (f *Fetcher) serveDiff(plan *cachePlan, versions []archive.Version, o Options) (Result, error) {
	if len(versions) < 2 {
		return Result{}, errs.New(errs.Unreadable, "only one stored version of %s, nothing to diff", plan.entry.URL).
			WithHint("fetch again later or use --refresh first")
	}
	previous := versions[len(versions)-2]
	current := versions[len(versions)-1]
	oldMarkdown, err := f.Archive.Markdown(plan.entry, previous.Name)
	if err != nil {
		return Result{}, err
	}
	newMarkdown, err := f.Archive.Markdown(plan.entry, current.Name)
	if err != nil {
		return Result{}, err
	}
	diff := archive.Diff(string(oldMarkdown), string(newMarkdown))
	res, err := f.serveStored(plan, &current, output.CacheFresh, o)
	if err != nil {
		return Result{}, err
	}
	if diff == "" {
		res.Envelope.Warnings = append(res.Envelope.Warnings, "no change between the two newest versions")
		res.Envelope.Markdown = "No change between " + previous.Name + " and " + current.Name + ".\n"
	} else {
		res.Envelope.Markdown = diff
	}
	res.Envelope.Tokens = textcap.Tokens(res.Envelope.Markdown)
	return res, nil
}

// absDuration returns the absolute value of d.
func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// titleFromMarkdown recovers a title from the first heading of stored markdown.
func titleFromMarkdown(markdown string) string {
	for _, line := range strings.Split(markdown, "\n") {
		if strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "# "))
		}
	}
	return ""
}

// storedTitle recovers the title a stored version carries: the recorded one,
// else the first heading, because a provider may keep the title out of the body.
func storedTitle(meta archive.Meta, markdown string) string {
	if meta.Title != "" {
		return meta.Title
	}
	return titleFromMarkdown(markdown)
}

// freshnessOf reads the cache policy the server declared.
func freshnessOf(h http.Header) archive.Freshness {
	cacheControl := strings.Join(h.Values("Cache-Control"), ", ")
	fresh := archive.Freshness{
		CacheControl: cacheControl,
		NoStore:      hasDirective(cacheControl, "no-store"),
		Private:      hasDirective(cacheControl, "private"),
	}
	if raw := h.Get("Expires"); raw != "" {
		if at, err := http.ParseTime(raw); err == nil {
			fresh.Expires = &at
		}
	}
	return fresh
}

// hasDirective reports whether a Cache-Control value carries a directive.
func hasDirective(cacheControl, want string) bool {
	for _, directive := range strings.Split(cacheControl, ",") {
		name, _, _ := strings.Cut(strings.TrimSpace(directive), "=")
		if strings.EqualFold(name, want) {
			return true
		}
	}
	return false
}
