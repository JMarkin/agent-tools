//go:build live

package tests

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
)

// manualOrder is the order the report prints its lines in.
var manualOrder = []string{"token", "whoami", "private-meta", "root", "file", "tree", "json", "leak", "notfound", "private-root", "private-file", "bad-token"}

// manualResult is one line of the report.
type manualResult struct {
	name   string
	ok     bool
	detail string
}

// manualReport collects the lines and prints them at the end, so a failure in
// one check still shows the rest.
type manualReport struct {
	t      *testing.T
	lines  []manualResult
	failed int
}

// add records one line.
func (r *manualReport) add(name string, err error, detail string) {
	r.t.Helper()
	if err != nil {
		r.failed++
		r.lines = append(r.lines, manualResult{name: name, ok: false, detail: err.Error()})
		return
	}
	r.lines = append(r.lines, manualResult{name: name, ok: true, detail: detail})
}

// skip records a line that could not run.
func (r *manualReport) skip(name, reason string) {
	r.lines = append(r.lines, manualResult{name: name, ok: true, detail: "skipped: " + reason})
}

// print writes the table and fails the test if any line failed.
func (r *manualReport) print() {
	r.t.Helper()
	r.t.Logf("%-14s %-5s %s", "STEP", "STATE", "DETAIL")
	for _, name := range manualOrder {
		for _, line := range r.lines {
			if line.name != name {
				continue
			}
			state := "ok"
			if !line.ok {
				state = "FAIL"
			}
			r.t.Logf("%-14s %-5s %s", line.name, state, line.detail)
		}
	}
	if r.failed > 0 {
		r.t.Fatalf("%d check(s) failed", r.failed)
	}
}

// liveFetcher builds the static client: a repository read needs no engine.
func liveFetcher(t *testing.T) *fetch.Fetcher {
	t.Helper()
	g, err := client.NewGuard(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	c, err := client.New(client.Options{Timeout: 30 * time.Second, Guard: g})
	if err != nil {
		t.Fatal(err)
	}
	return &fetch.Fetcher{Client: c}
}

// liveToken reads the token the owner exported and a fingerprint safe to print.
func liveToken() (token, fingerprint string) {
	token = strings.TrimSpace(os.Getenv("JGET_GITHUB_TOKEN"))
	if token == "" {
		return "", "unset"
	}
	sum := sha256.Sum256([]byte(token))
	return token, hex.EncodeToString(sum[:])[:8]
}

// liveOptions is one read with the token, uncached so every run hits the service.
func liveOptions(raw, token string) fetch.Options {
	o := fetch.Options{URL: raw, NoCache: true, CredFP: "live"}
	if token != "" {
		o.GitHub = &fetch.GitHubCredential{Token: token, Source: "env:JGET_GITHUB_TOKEN"}
	}
	return o
}

// read performs one read and returns the document and its envelope.
func read(t *testing.T, f *fetch.Fetcher, raw, token string) (fetch.Result, error) {
	t.Helper()
	return f.Fetch(context.Background(), liveOptions(raw, token))
}

// wantsProvider checks the document really came from the repository path.
func wantsProvider(t *testing.T, res fetch.Result) error {
	t.Helper()
	if res.Envelope.Provider != "github" || res.Envelope.ResolvedMode != "provider" {
		return errors.New("provider = " + res.Envelope.Provider + ", mode = " + res.Envelope.ResolvedMode + ", want github/provider")
	}
	if strings.TrimSpace(res.Document.Markdown) == "" {
		return errors.New("empty document")
	}
	return nil
}

// TestManualGitHub is the owner-run checklist of the repository read path. It
// needs the live build tag and a repository the token can read:
//
//	JGET_GITHUB_TOKEN=... JGET_LIVE_GITHUB_REPO=owner/repo make -C jget github-live
//
// Every line prints its state, so a partial result still reads.
func TestManualGitHub(t *testing.T) {
	repo := strings.TrimSpace(os.Getenv("JGET_LIVE_GITHUB_REPO"))
	if repo == "" {
		t.Skip("JGET_LIVE_GITHUB_REPO is unset: name a repository the token can read")
	}
	token, fingerprint := liveToken()
	f := liveFetcher(t)
	r := &manualReport{t: t}
	base := "https://github.com/" + repo

	if token == "" {
		r.skip("token", "JGET_GITHUB_TOKEN is unset: the public checks run anonymously, private and 401 checks skip")
	} else {
		r.add("token", nil, "fingerprint "+fingerprint+" (value never printed)")
	}

	// Public reads: the three shapes an agent asks for.
	file := strings.TrimSpace(os.Getenv("JGET_LIVE_GITHUB_FILE"))
	if file == "" {
		file = "README.md"
	}
	root, err := read(t, f, base, token)
	if err == nil {
		err = wantsProvider(t, root)
	}
	if err == nil && !strings.Contains(root.Document.Markdown, "Default branch:") {
		err = errors.New("the root document names no default branch")
	}
	r.add("root", err, describe(root, err))

	fileRes, err := read(t, f, base+"/blob/HEAD/"+file, token)
	if err == nil {
		err = wantsProvider(t, fileRes)
	}
	if err == nil && !strings.Contains(fileRes.Document.Markdown, "```") {
		err = errors.New("the file document is not fenced")
	}
	if err != nil && strings.Contains(errorText(err), "not found") {
		err = fmt.Errorf("%w (set JGET_LIVE_GITHUB_FILE to a path this repository has)", err)
	}
	r.add("file", err, describe(fileRes, err))

	tree, err := read(t, f, base+"/tree/HEAD", token)
	if err == nil {
		err = wantsProvider(t, tree)
	}
	if err == nil && !strings.Contains(tree.Document.Markdown, "| Name |") {
		err = errors.New("the listing has no entry table")
	}
	r.add("tree", err, describe(tree, err))

	// The envelope an agent parses.
	raw, err := json.Marshal(fileRes.Envelope)
	switch {
	case err != nil:
		r.skip("json", "the file read failed, so there is no envelope to parse")
	case !strings.Contains(string(raw), `"provider":"github"`):
		r.add("json", errors.New("the envelope does not name the provider"), "")
	default:
		r.add("json", nil, fmt.Sprintf("envelope bytes %d", len(raw)))
	}

	// The token must not reach the payload the owner can see.
	var leak error
	if token != "" {
		for name, res := range map[string]fetch.Result{"root": root, "file": fileRes, "tree": tree} {
			body, _ := json.Marshal(res.Envelope)
			if strings.Contains(string(body), token) || strings.Contains(res.Document.Markdown, token) {
				leak = errors.New("the token appears in the " + name + " envelope or markdown")
			}
		}
	}
	r.add("leak", leak, "token absent from every envelope and document")

	// A missing repository is a classified refusal, not a page.
	missing := fmt.Sprintf("%s-nosuchrepo-%d", base, time.Now().UnixNano())
	_, err = read(t, f, missing, token)
	switch code := errs.CodeOf(err); code {
	case errs.OK: // a page answered where a refusal was expected
		err = errors.New("no refusal for a repository that does not exist")
	case errs.Busy:
		// The anonymous ceiling is shared, so a spent quota says nothing about
		// the classifier; a token removes the ambiguity.
		r.skip("notfound", "the quota is exhausted, so the refusal cannot be told apart; rerun with JGET_GITHUB_TOKEN")
		err = nil
	case errs.NotFound:
		err = nil
	default:
		err = fmt.Errorf("code %d, want 4 (not found): %s", code, errorText(err))
	}
	r.add("notfound", err, "exit 4 for a repository that does not exist")

	// The private repository needs the token.
	private := strings.TrimSpace(os.Getenv("JGET_LIVE_GITHUB_PRIVATE"))
	switch {
	case private == "":
		r.skip("whoami", "JGET_GITHUB_TOKEN or JGET_LIVE_GITHUB_PRIVATE is unset")
		r.skip("private-meta", "JGET_LIVE_GITHUB_PRIVATE is unset")
		r.skip("private-root", "JGET_LIVE_GITHUB_PRIVATE is unset")
		r.skip("private-file", "JGET_LIVE_GITHUB_PRIVATE is unset")
		r.skip("bad-token", "JGET_LIVE_GITHUB_PRIVATE is unset, so a 401 cannot be provoked")
	case token == "":
		r.skip("whoami", "JGET_GITHUB_TOKEN is unset")
		r.skip("private-meta", "JGET_GITHUB_TOKEN is unset")
		r.skip("private-root", "JGET_GITHUB_TOKEN is unset")
		r.skip("private-file", "JGET_GITHUB_TOKEN is unset")
		r.skip("bad-token", "JGET_GITHUB_TOKEN is unset")
	default:
		// Who the token is, and what scopes it carries: a valid token with no
		// access to the repository explains a 404 without blaming the read.
		detail, whoErr := whoami(t, f, token)
		r.add("whoami", whoErr, detail)
		meta, metaErr := privateMeta(t, f, private, token)
		r.add("private-meta", metaErr, meta)

		privateBase := "https://github.com/" + private
		priv, perr := read(t, f, privateBase, token)
		if perr == nil {
			perr = wantsProvider(t, priv)
		}
		if errs.CodeOf(perr) == errs.NotFound {
			perr = fmt.Errorf("%w (the interface says this repository is not visible to the token; see private-meta)", perr)
		}
		r.add("private-root", perr, describe(priv, perr))

		privFile, ferr := read(t, f, privateBase+"/blob/HEAD/"+file, token)
		if ferr == nil {
			ferr = wantsProvider(t, privFile)
		}
		r.add("private-file", ferr, describe(privFile, ferr))

		// A syntactically valid but wrong token must be refused as a credential.
		wrong := strings.Repeat("0", 40)
		_, berr := read(t, f, privateBase, wrong)
		if code := errs.CodeOf(berr); code != errs.Auth {
			berr = fmt.Errorf("code %d, want 5 (credential rejected): %s", code, errorText(berr))
		} else {
			berr = nil
		}
		r.add("bad-token", berr, "exit 5 for a rejected token")
	}

	r.print()
}

// apiCall performs one interface request with the token, bypassing the read path.
func apiCall(t *testing.T, f *fetch.Fetcher, raw, token string) (*client.Response, error) {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	header.Set("Accept", "application/vnd.github+json")
	if token != "" {
		header.Set("Authorization", "Bearer "+token)
	}
	return f.Client.Do(context.Background(), &client.Request{Method: http.MethodGet, URL: u, Header: header})
}

// whoami reports which account the token belongs to and what it may do.
func whoami(t *testing.T, f *fetch.Fetcher, token string) (string, error) {
	t.Helper()
	resp, err := apiCall(t, f, "https://api.github.com/user", token)
	if err != nil {
		return "", err
	}
	if resp.Status != http.StatusOK {
		return "", fmt.Errorf("/user answers http %d", resp.Status)
	}
	var body struct {
		Login string `json:"login"`
	}
	if err := json.Unmarshal(resp.Body, &body); err != nil {
		return "", fmt.Errorf("/user answered no readable JSON: %w", err)
	}
	return fmt.Sprintf("token of %s, scopes: %s", body.Login, scopesOf(resp.Header)), nil
}

// scopesOf names the permission list the interface reported.
func scopesOf(header http.Header) string {
	if scopes := strings.TrimSpace(header.Get("X-OAuth-Scopes")); scopes != "" {
		return scopes + " (classic)"
	}
	if perms := strings.TrimSpace(header.Get("X-Accepted-GitHub-Permissions")); perms != "" {
		return perms + " (fine-grained, accepted)"
	}
	return "none reported (a fine-grained token reports permissions, not scopes)"
}

// privateMeta asks the interface about the private repository directly, so a
// refusal is separated from a read that never reached it.
func privateMeta(t *testing.T, f *fetch.Fetcher, repo, token string) (string, error) {
	t.Helper()
	if strings.Contains(repo, "://") || strings.Count(repo, "/") != 1 {
		return "", fmt.Errorf("JGET_LIVE_GITHUB_PRIVATE = %q, want owner/repo", repo)
	}
	resp, err := apiCall(t, f, "https://api.github.com/repos/"+repo, token)
	if err != nil {
		return "", err
	}
	switch resp.Status {
	case http.StatusOK:
		var body struct {
			Private bool `json:"private"`
		}
		_ = json.Unmarshal(resp.Body, &body)
		return fmt.Sprintf("/repos/%s answers 200, private=%v", repo, body.Private), nil
	case http.StatusNotFound:
		return "", fmt.Errorf("/repos/%s answers 404: the token authenticates but does not see the repository "+
			"(a fine-grained token must select it and, for an organization, be approved; a classic one needs the repo scope)", repo)
	default:
		return "", fmt.Errorf("/repos/%s answers http %d", repo, resp.Status)
	}
}

// describe names what a read answered, or the error.
func describe(res fetch.Result, err error) string {
	if err != nil {
		return err.Error()
	}
	commit := res.Document.Meta["commit"]
	if len(commit) > 7 {
		commit = commit[:7]
	}
	return fmt.Sprintf("provider %s, %d bytes, commit %s", res.Envelope.Provider, len(res.Document.Markdown), commit)
}

// errorText keeps a nil error out of the report.
func errorText(err error) string {
	if err == nil {
		return "no error"
	}
	return err.Error()
}
