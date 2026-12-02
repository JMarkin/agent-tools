//go:build live

package tests

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
)

// codeHostCase names one check every kind runs.
type codeHostCase string

// The cases, in the order the report prints them.
const (
	caseRoot     codeHostCase = "root"
	caseFile     codeHostCase = "file"
	caseTree     codeHostCase = "tree"
	casePrivate  codeHostCase = "private"
	caseBadToken codeHostCase = "bad-token"
	caseMissing  codeHostCase = "missing"
	caseQuota    codeHostCase = "quota"
)

// caseOrder is the print order of the case column.
var caseOrder = []codeHostCase{caseRoot, caseFile, caseTree, casePrivate, caseBadToken, caseMissing, caseQuota}

// shapes spells the three links one kind's own web UI produces, so the checklist
// reads each host the way a person copies the address bar.
type shapes struct {
	root func(base, repo string) string
	tree func(base, repo, ref string) string
	file func(base, repo, ref, path string) string
}

// forgejoShapes serves both kinds of one implementation: their URL grammars match.
var forgejoShapes = shapes{
	root: func(base, repo string) string { return base + "/" + repo },
	tree: func(base, repo, ref string) string { return base + "/" + repo + "/src/branch/" + ref },
	file: func(base, repo, ref, path string) string {
		return base + "/" + repo + "/src/branch/" + ref + "/" + path
	},
}

// kindPlan is what one kind needs: the variable holding its deployment and the
// links its UI uses. A kind without a default URL skips until its variable is set.
type kindPlan struct {
	kind       fetch.Kind
	urlEnv     string
	defaultURL string
	shapes
}

// kindPlans lists the kinds in the order the report prints them.
var kindPlans = []kindPlan{
	{
		kind: fetch.KindGitHub, urlEnv: "JGET_LIVE_GITHUB_URL", defaultURL: "https://github.com",
		shapes: shapes{
			root: func(base, repo string) string { return base + "/" + repo },
			tree: func(base, repo, ref string) string { return base + "/" + repo + "/tree/" + ref },
			file: func(base, repo, ref, path string) string { return base + "/" + repo + "/blob/" + ref + "/" + path },
		},
	},
	{
		kind: fetch.KindGitLab, urlEnv: "JGET_LIVE_GITLAB_URL",
		shapes: shapes{
			root: func(base, repo string) string { return base + "/" + repo },
			tree: func(base, repo, ref string) string { return base + "/" + repo + "/-/tree/" + ref },
			file: func(base, repo, ref, path string) string { return base + "/" + repo + "/-/blob/" + ref + "/" + path },
		},
	},
	{kind: fetch.KindForgejo, urlEnv: "JGET_LIVE_FORGEJO_URL", shapes: forgejoShapes},
	{kind: fetch.KindGitea, urlEnv: "JGET_LIVE_GITEA_URL", shapes: forgejoShapes},
}

// codeHostLine is one printed line: the state and what it saw.
type codeHostLine struct {
	state  string
	detail string
}

// kindReport collects one kind's lines and prints them at the end, so a failing
// case still shows the cases after it.
type kindReport struct {
	t      *testing.T
	kind   fetch.Kind
	lines  map[codeHostCase]codeHostLine
	failed int
	// quota records a refusal the host produced, the only way the quota case runs.
	quota bool
}

// record stores one line: no error is a pass, an error is a failure.
func (r *kindReport) record(c codeHostCase, err error, detail string) {
	if err != nil {
		r.failed++
		r.lines[c] = codeHostLine{state: "FAIL", detail: err.Error()}
		return
	}
	r.lines[c] = codeHostLine{state: "ok", detail: detail}
}

// skip stores a line that could not run and names the variable to set.
func (r *kindReport) skip(c codeHostCase, reason string) {
	r.lines[c] = codeHostLine{state: "skipped", detail: reason}
}

// print writes every case line and returns the number of failures.
func (r *kindReport) print() int {
	for _, c := range caseOrder {
		line, ok := r.lines[c]
		if !ok {
			line = codeHostLine{state: "skipped", detail: "the case did not run"}
		}
		r.t.Logf("%-8s %-10s %-8s %s", r.kind, c, line.state, line.detail)
	}
	return r.failed
}

// skipAll records every case as skipped for one reason.
func (r *kindReport) skipAll(reason string) int {
	for _, c := range caseOrder {
		r.skip(c, reason)
	}
	return r.print()
}

// kindEnv builds the variable one kind's case reads: JGET_LIVE_<KIND>_<SUFFIX>.
func kindEnv(kind fetch.Kind, suffix string) string {
	return "JGET_LIVE_" + strings.ToUpper(string(kind)) + "_" + suffix
}

// kindToken reads the token of one kind the way the tool does: the kind's
// variable, since an unnamed entry has no named one. It returns the source label
// the report may print and never the value.
func kindToken(kind fetch.Kind) (token, source string) {
	name := "JGET_" + strings.ToUpper(string(kind)) + "_TOKEN"
	return strings.TrimSpace(os.Getenv(name)), "env:" + name
}

// codeHostOptions is one uncached read through the declared entry, so every case
// reaches the host and the seam attaches the credential.
func codeHostOptions(raw string, entry fetch.Entry) fetch.Options {
	return fetch.Options{URL: raw, NoCache: true, CredFP: "live", CodeHosts: []fetch.Entry{entry}}
}

// codeHostFetcher builds the static client with the declared origins exempt from
// the private-address refusal, which is what the tool does for [[code_hosts]].
func codeHostFetcher(t *testing.T, bases []string) *fetch.Fetcher {
	t.Helper()
	g, err := client.NewGuard(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	g.AllowOrigins(bases)
	c, err := client.New(client.Options{Timeout: 30 * time.Second, Guard: g})
	if err != nil {
		t.Fatal(err)
	}
	return &fetch.Fetcher{Client: c}
}

// wantsSeam checks the answer came from the repository, not from a rendered page.
func wantsSeam(res fetch.Result) error {
	if res.Envelope.ResolvedMode != "provider" {
		return errors.New("mode = " + res.Envelope.ResolvedMode + ", want provider: the URL was read as a page")
	}
	if strings.TrimSpace(res.Document.Markdown) == "" {
		return errors.New("empty document")
	}
	return nil
}

// readLink performs one read and notes a quota refusal, which only the host can cause.
func (r *kindReport) readLink(f *fetch.Fetcher, entry fetch.Entry, raw string) (fetch.Result, error) {
	res, err := f.Fetch(context.Background(), codeHostOptions(raw, entry))
	if errs.CodeOf(err) == errs.Busy {
		r.quota = true
	}
	return res, err
}

// TestManualCodeHosts is the owner-run checklist of the code-host read path. It
// reads one repository per kind through that kind's own interface:
//
//	JGET_LIVE_GITLAB_URL=https://gitlab.example.com JGET_LIVE_GITLAB_REPO=team/app \
//	  JGET_GITLAB_TOKEN=... make -C jget codehosts-live
//
// Tokens come from JGET_<KIND>_TOKEN, never from a flag. Every case prints one
// line, and a case whose variables are unset skips instead of failing.
func TestManualCodeHosts(t *testing.T) {
	bases := make([]string, 0, len(kindPlans))
	for _, plan := range kindPlans {
		if base := planBase(plan); base != "" {
			bases = append(bases, base)
		}
	}
	f := codeHostFetcher(t, bases)
	failed := 0
	for _, plan := range kindPlans {
		failed += runKind(t, f, plan)
	}
	if failed > 0 {
		t.Fatalf("%d check(s) failed", failed)
	}
}

// planBase returns the deployment one kind reads on, or an empty string when the
// owner declared none and the kind has no default.
func planBase(plan kindPlan) string {
	if base := strings.TrimSpace(os.Getenv(plan.urlEnv)); base != "" {
		return strings.TrimSuffix(base, "/")
	}
	return plan.defaultURL
}

// runKind runs every case of one kind and returns its failures.
func runKind(t *testing.T, f *fetch.Fetcher, plan kindPlan) int {
	r := &kindReport{t: t, kind: plan.kind, lines: make(map[codeHostCase]codeHostLine)}
	base := planBase(plan)
	repo := strings.TrimSpace(os.Getenv(kindEnv(plan.kind, "REPO")))
	switch {
	case base == "":
		return r.skipAll(plan.urlEnv + " is unset: name the deployment this kind reads on")
	case repo == "":
		return r.skipAll(kindEnv(plan.kind, "REPO") + " is unset: name a repository this host serves")
	}
	readKind(r, f, plan, base, repo)
	return r.print()
}

// readKind runs the cases of one declared kind: the three shapes, the credential,
// the two provocable refusals and the quota the host may report on its own.
func readKind(r *kindReport, f *fetch.Fetcher, plan kindPlan, base, repo string) {
	token, source := kindToken(r.kind)
	entry := fetch.Entry{Kind: r.kind, Base: base}
	if token != "" {
		entry.Token, entry.Source = token, source
	}
	rootURL := plan.root(base, repo)

	// A link that names no ref must take the host's default branch, never a guess.
	root, err := r.readLink(f, entry, rootURL)
	ref := ""
	if err == nil {
		err = wantsSeam(root)
	}
	if err == nil {
		if ref = strings.TrimSpace(root.Document.Meta["ref"]); ref == "" {
			err = errors.New("the root document names no ref")
		}
	}
	if err == nil && !strings.Contains(root.Document.Markdown, "Default branch: `"+ref+"`") {
		err = errors.New("the root document does not report " + ref + " as the default branch")
	}
	r.record(caseRoot, err, describe(root, err))

	path := strings.TrimSpace(os.Getenv(kindEnv(r.kind, "FILE")))
	if path == "" {
		path = "README.md"
	}
	switch {
	case err != nil:
		r.skip(caseFile, "the root read failed, so the default branch is unknown")
		r.skip(caseTree, "the root read failed, so the default branch is unknown")
	default:
		r.fileCase(f, entry, plan.file(base, repo, ref, path), path)
		r.treeCase(f, entry, plan.tree(base, repo, ref))
	}

	r.privateCase(f, token, source, base, repo)
	r.badTokenCase(f, base, repo)
	r.missingCase(f, entry, base, repo)

	if r.quota {
		r.record(caseQuota, nil, "the host reported an exhausted quota, exit 6")
		return
	}
	r.skip(caseQuota, "the host reported no exhausted quota: only the host can exhaust it")
}

// fileCase reads the file link and checks the bytes are fenced, not a page.
func (r *kindReport) fileCase(f *fetch.Fetcher, entry fetch.Entry, raw, path string) {
	res, err := r.readLink(f, entry, raw)
	if err == nil {
		err = wantsSeam(res)
	}
	if err == nil && !strings.Contains(res.Document.Markdown, "```") {
		err = errors.New("the file document is not fenced")
	}
	if err != nil && strings.Contains(errorText(err), "not found") {
		err = fmt.Errorf("%w (set %s to a path this repository has)", err, kindEnv(r.kind, "FILE"))
	}
	r.record(caseFile, err, fmt.Sprintf("%s: %s", path, describe(res, err)))
}

// treeCase reads the tree link and checks the entry table came back.
func (r *kindReport) treeCase(f *fetch.Fetcher, entry fetch.Entry, raw string) {
	res, err := r.readLink(f, entry, raw)
	if err == nil {
		err = wantsSeam(res)
	}
	if err == nil && !strings.Contains(res.Document.Markdown, "| Name |") {
		err = errors.New("the answer has no entry table")
	}
	r.record(caseTree, err, describe(res, err))
}

// privateCase reads the repository the token may see, so a token that is not sent
// or not accepted shows up here rather than as a 404 in another case.
func (r *kindReport) privateCase(f *fetch.Fetcher, token, source, base, repo string) {
	if token == "" {
		r.skip(casePrivate, kindTokenName(r.kind)+" is unset: the read is anonymous")
		return
	}
	private := strings.TrimSpace(os.Getenv(kindEnv(r.kind, "PRIVATE")))
	if private == "" {
		private = repo
	}
	entry := fetch.Entry{Kind: r.kind, Base: base, Token: token, Source: source}
	res, err := r.readLink(f, entry, base+"/"+private)
	if err == nil {
		err = wantsSeam(res)
	}
	if errs.CodeOf(err) == errs.NotFound {
		err = fmt.Errorf("%w (the interface does not show %s to this credential; a 404 here is not a permission error)", err, private)
	}
	r.record(casePrivate, err, fmt.Sprintf("%s via %s: %s", private, source, describe(res, err)))
}

// badTokenCase sends a syntactically valid wrong token and expects exit 5.
func (r *kindReport) badTokenCase(f *fetch.Fetcher, base, repo string) {
	entry := fetch.Entry{Kind: r.kind, Base: base, Token: strings.Repeat("0", 40), Source: "live:wrong-token"}
	_, err := r.readLink(f, entry, base+"/"+repo)
	if code := errs.CodeOf(err); code != errs.Auth {
		err = fmt.Errorf("code %d, want 5 (credential rejected), got: %s", code, errorText(err))
	} else {
		err = nil
	}
	r.record(caseBadToken, err, "exit 5 for a rejected token")
}

// missingCase asks for a repository that does not exist and expects exit 4.
func (r *kindReport) missingCase(f *fetch.Fetcher, entry fetch.Entry, base, repo string) {
	missing := fmt.Sprintf("%s/%s-nosuchrepo-%d", base, repo, time.Now().UnixNano())
	_, err := r.readLink(f, entry, missing)
	switch code := errs.CodeOf(err); code {
	case errs.OK:
		err = errors.New("no refusal for a repository that does not exist")
	case errs.Busy:
		// A spent quota is the host's state, so the refusal cannot be told apart.
		r.skip(caseMissing, "the quota is exhausted, so exit 4 cannot be told apart; rerun with "+kindTokenName(r.kind))
		return
	case errs.NotFound:
		err = nil
	default:
		err = fmt.Errorf("code %d, want 4 (not found): %s", code, errorText(err))
	}
	r.record(caseMissing, err, "exit 4 for a repository that does not exist")
}

// kindTokenName names the variable a kind's token comes from.
func kindTokenName(kind fetch.Kind) string {
	_, source := kindToken(kind)
	return strings.TrimPrefix(source, "env:")
}
