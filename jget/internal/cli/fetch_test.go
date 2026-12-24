package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/textcap"
)

const pageHTML = `<!doctype html><html><head><title>Garden tools</title></head><body><article>
<h1>Garden tools</h1>
<p>A spade, a fork and a good pair of gloves cover most of the work in a small garden.
The fork breaks up compacted soil, the spade moves it, and the gloves keep your hands intact.</p>
<p>Keep the blades sharp and oiled, and store everything under cover for the winter months.</p>
</article></body></html>`

// runCLI executes the command tree with an isolated home.
func runCLI(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	inTempHome(t)
	var out, errOut bytes.Buffer
	code = Main(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

// fixture serves one HTML page and records the request.
func fixture(t *testing.T, body, contentType string) (*httptest.Server, *http.Header) {
	t.Helper()
	seen := &http.Header{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = r.Header.Clone()
		w.Header().Set("Content-Type", contentType)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv, seen
}

func TestFetchPrintsMarkdown(t *testing.T) {
	srv, _ := fixture(t, pageHTML, "text/html; charset=utf-8")
	code, out, errOut := runCLI(t, "fetch", srv.URL)
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, "# Garden tools") {
		t.Fatalf("markdown missing:\n%s", out)
	}
	if errOut != "" {
		t.Fatalf("stderr should be quiet: %q", errOut)
	}
}

func TestFetchJSONEnvelope(t *testing.T) {
	srv, _ := fixture(t, pageHTML, "text/html")
	code, out, errOut := runCLI(t, "fetch", srv.URL, "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	var env output.Envelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}
	if env.Schema != output.Schema || env.ResolvedMode != output.ModeStatic {
		t.Fatalf("envelope = %+v", env)
	}
	if env.Classification != "content" || env.Tokens == 0 {
		t.Fatalf("envelope = %+v", env)
	}
}

func TestFetchJSONL(t *testing.T) {
	srv, _ := fixture(t, pageHTML, "text/html")
	code, out, _ := runCLI(t, "fetch", srv.URL, "--format=jsonl")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d", code)
	}
	if strings.Count(strings.TrimSpace(out), "\n") != 0 {
		t.Fatalf("jsonl carries more than one line: %q", out)
	}
}

func TestFetchMetadataFrontMatter(t *testing.T) {
	srv, _ := fixture(t, pageHTML, "text/html")
	code, out, _ := runCLI(t, "fetch", srv.URL, "--meta")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d", code)
	}
	if !strings.HasPrefix(out, "---\nurl: ") {
		t.Fatalf("front matter missing:\n%s", out)
	}
}

func TestFetchJSONPath(t *testing.T) {
	srv, _ := fixture(t, `{"items":[{"title":"first"},{"title":"second"}]}`, "application/json")
	code, out, errOut := runCLI(t, "fetch", srv.URL, "--json-path=items.1.title")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, `"second"`) || strings.Contains(out, `"first"`) {
		t.Fatalf("subtree missing:\n%s", out)
	}
}

func TestFetchJSONPathMissingKeyIsAUsageError(t *testing.T) {
	srv, _ := fixture(t, `{"a":1}`, "application/json")
	code, out, errOut := runCLI(t, "fetch", srv.URL, "--json-path=a.b")
	if code != int(errs.Usage) {
		t.Fatalf("exit = %d, want %d: %s", code, errs.Usage, errOut)
	}
	if out != "" {
		t.Fatalf("stdout should stay empty: %q", out)
	}
	if !strings.Contains(errOut, "json path") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestFetchNativeMarkdownMode(t *testing.T) {
	srv, _ := fixture(t, "# Ready\n\nbody\n", "text/markdown")
	code, out, _ := runCLI(t, "fetch", srv.URL, "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d", code)
	}
	var env output.Envelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	if env.ResolvedMode != output.ModeMarkdown {
		t.Fatalf("mode = %q", env.ResolvedMode)
	}
}

func TestFetchRawHTML(t *testing.T) {
	srv, _ := fixture(t, pageHTML, "text/html")
	code, out, _ := runCLI(t, "fetch", srv.URL, "--raw-html")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out, "<article>") {
		t.Fatalf("raw body lost:\n%s", out)
	}
}

func TestFetchWritesToFile(t *testing.T) {
	dir := inTempHome(t)
	srv, _ := fixture(t, pageHTML, "text/html")
	dest := filepath.Join(dir, "page.md")
	code, out, errOut := runCLI(t, "fetch", srv.URL, "-o", dest)
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if out != "" {
		t.Fatalf("stdout should be empty with -o: %q", out)
	}
	written, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(written), "# Garden tools") {
		t.Fatalf("file content = %q", written)
	}
}

func TestFetchHeadersAndMethodReachTheServer(t *testing.T) {
	srv, seen := fixture(t, "text/plain", "text/plain")
	code, _, errOut := runCLI(t, "fetch", srv.URL,
		"--header", "Authorization: Bearer secret-token",
		"--cookie", "sid=abc",
		"--method", "POST",
		"--data", "payload",
	)
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if got := seen.Get("Authorization"); got != "Bearer secret-token" {
		t.Fatalf("authorization = %q", got)
	}
	if got := seen.Get("Cookie"); !strings.Contains(got, "sid=abc") {
		t.Fatalf("cookie = %q", got)
	}
}

func TestFetch404IsNetwork(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	code, out, errOut := runCLI(t, "fetch", srv.URL)
	if code != int(errs.Network) {
		t.Fatalf("exit = %d, want %d (network)", code, errs.Network)
	}
	if out != "" {
		t.Fatalf("payload written on failure: %q", out)
	}
	if !strings.HasPrefix(errOut, "jget: error: ") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestFetchRequiresOneURL(t *testing.T) {
	code, _, errOut := runCLI(t, "fetch")
	if code != int(errs.Usage) {
		t.Fatalf("exit = %d, want usage", code)
	}
	if !strings.Contains(errOut, "needs exactly one URL") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestColorAppliesToPreRunErrors(t *testing.T) {
	code, alwaysOut, alwaysErr := runCLI(t, "fetch", "--color=always")
	if code != int(errs.Usage) {
		t.Fatalf("exit = %d, want usage", code)
	}
	if !strings.Contains(alwaysErr, "\x1b[") {
		t.Fatalf("--color=always stderr = %q, want ANSI", alwaysErr)
	}
	code, neverOut, neverErr := runCLI(t, "fetch", "--color=never")
	if code != int(errs.Usage) {
		t.Fatalf("exit = %d, want usage", code)
	}
	if strings.Contains(neverErr, "\x1b[") {
		t.Fatalf("--color=never stderr = %q, want no ANSI", neverErr)
	}
	if alwaysOut != "" || neverOut != "" {
		t.Fatalf("stdout = %q / %q, want empty", alwaysOut, neverOut)
	}
}

func TestColorTouchesStderrOnly(t *testing.T) {
	srv, _ := fixture(t, pageHTML, "text/html")
	t.Setenv("JGET_GUARD_BYPASS", "1") // the cheapest source of a stderr line
	_, alwaysOut, alwaysErr := runCLI(t, "fetch", srv.URL, "--color=always")
	_, neverOut, neverErr := runCLI(t, "fetch", srv.URL, "--color=never")
	if alwaysOut != neverOut {
		t.Fatalf("stdout depends on --color:\nalways = %q\nnever  = %q", alwaysOut, neverOut)
	}
	if strings.Contains(neverOut, "\x1b[") || strings.Contains(neverErr, "\x1b[") {
		t.Fatalf("--color=never emitted ANSI: out=%q err=%q", neverOut, neverErr)
	}
	if want := "jget: \x1b[33mwarn\x1b[0m: guard bypass enabled"; !strings.Contains(alwaysErr, want) {
		t.Fatalf("--color=always stderr = %q, want %q", alwaysErr, want)
	}
}

// stubBrowser is a fixed renderer for the escalation path.
type stubBrowser struct {
	html string
}

func (b stubBrowser) Render(context.Context, string, []*http.Cookie) ([]byte, error) {
	return []byte(b.html), nil
}

func TestFetchEscalatesToBrowser(t *testing.T) {
	previous := browserFactory
	browserFactory = func() fetch.Browser { return stubBrowser{html: pageHTML} }
	t.Cleanup(func() { browserFactory = previous })

	srv, _ := fixture(t, `<!doctype html><html><head><title>App</title></head><body><div id="app"></div></body></html>`, "text/html")
	code, out, _ := runCLI(t, "fetch", srv.URL, "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d", code)
	}
	var env output.Envelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	if env.ResolvedMode != output.ModeBrowser {
		t.Fatalf("mode = %q", env.ResolvedMode)
	}
}

func TestFetchNoBrowserSkipsTheRender(t *testing.T) {
	previous := browserFactory
	browserFactory = func() fetch.Browser { return stubBrowser{html: pageHTML} }
	t.Cleanup(func() { browserFactory = previous })

	srv, _ := fixture(t, `<!doctype html><html><head><title>App</title></head><body><div id="app"></div></body></html>`, "text/html")
	code, out, errOut := runCLI(t, "fetch", srv.URL, "--no-browser")
	if code != int(errs.Unreadable) {
		t.Fatalf("exit = %d, want unreadable", code)
	}
	if out != "" {
		t.Fatalf("payload written for a rejected page: %q", out)
	}
	if !strings.Contains(errOut, "rendering is unavailable") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestFetchMaxTokens(t *testing.T) {
	inTempHome(t) // one archive across the calls, so the cap meets a stored version
	long := pageHTML + strings.Repeat("<p>More garden advice, repeated often.</p>", 300)
	srv, _ := fixture(t, long, "text/html")
	if code, _, errOut := runAgain(t, "fetch", srv.URL); code != int(errs.OK) {
		t.Fatalf("uncapped fetch exit = %d, stderr = %s", code, errOut)
	}
	for _, format := range []string{"json", "jsonl"} {
		code, out, errOut := runAgain(t, "fetch", srv.URL, "--max-tokens", "30", "--format", format)
		if code != int(errs.OK) {
			t.Fatalf("%s exit = %d, stderr = %s", format, code, errOut)
		}
		var env output.Envelope
		if err := json.Unmarshal([]byte(out), &env); err != nil {
			t.Fatalf("%s: invalid json: %v\n%s", format, err, out)
		}
		if !env.Truncated || env.Tokens > 30 {
			t.Fatalf("%s envelope = tokens %d, truncated %v; want at most 30, true", format, env.Tokens, env.Truncated)
		}
	}
}

// thinHTML is a JavaScript shell: the quality gate rejects it, so only a render saves it.
const thinHTML = `<!doctype html><html><head><title>App</title></head><body><div id="app"></div></body></html>`

// TestNoBrowserSkipsTheRendererAndTheArtifact pins FR-006: --no-browser builds no
// renderer and never resolves the engine image, so a machine can never start.
func TestNoBrowserSkipsTheRendererAndTheArtifact(t *testing.T) {
	artifact := filepath.Join(t.TempDir(), "absent.smolmachine")
	t.Setenv("JGET_KITESURF_ARTIFACT", artifact)
	built := 0
	previous := browserFactory
	browserFactory = func() fetch.Browser {
		built++
		return stubBrowser{html: pageHTML}
	}
	t.Cleanup(func() { browserFactory = previous })

	srv, _ := fixture(t, thinHTML, "text/html")
	code, out, errOut := runCLI(t, "fetch", srv.URL, "--no-browser")
	if built != 0 {
		t.Fatalf("--no-browser built a renderer %d times", built)
	}
	if code != int(errs.Unreadable) {
		t.Fatalf("exit = %d, want unreadable without a render path: %s", code, errOut)
	}
	if strings.Contains(errOut, "engine") || strings.Contains(errOut, artifact) {
		t.Fatalf("--no-browser resolved the engine artifact: %q", errOut)
	}
	if out != "" {
		t.Fatalf("stdout = %q, want empty", out)
	}
}

// TestBrowserResolutionOrder pins the regression autodiscovery caused: an explicit
// --cdp-url wins over everything, even with no browser and no artifact on the host.
func TestBrowserResolutionOrder(t *testing.T) {
	inTempHome(t)
	a := newApp(&bytes.Buffer{}, &bytes.Buffer{}, strings.NewReader(""))
	a.cfg.BrowserPath = "/nope/chrome"
	a.cfg.KitesurfArtifact = filepath.Join(t.TempDir(), "absent.smolmachine")
	a.cfg.CDPURL = "ws://127.0.0.1:9333/devtools/browser"

	r := rendererOrFail(t, a)
	if r.CDPURL != a.cfg.CDPURL {
		t.Fatalf("CDPURL = %q, want %q", r.CDPURL, a.cfg.CDPURL)
	}
	if r.Path != "" || r.Artifact != "" {
		t.Fatalf("renderer = %+v, want the endpoint only", r)
	}

	a.cfg.CDPURL = ""
	r = rendererOrFail(t, a)
	if r.Path != a.cfg.BrowserPath {
		t.Fatalf("Path = %q, want the explicit executable %q", r.Path, a.cfg.BrowserPath)
	}
	if r.CDPURL != "" || r.Artifact != "" {
		t.Fatalf("renderer = %+v, want the explicit executable only", r)
	}

	a.cfg.BrowserPath = ""
	assertNoArtifactResolution(t, a)
	a.cfg.NoWarmEngine = true
	if _, err := a.browser(); err == nil || !strings.Contains(err.Error(), "engine unavailable") {
		t.Fatalf("err = %v, want the missing-artifact error", err)
	}
}

// assertNoArtifactResolution pins the ordering with no browser and no artifact: the
// warm engine needs neither, so a host that can run one must still resolve.
func assertNoArtifactResolution(t *testing.T, a *app) {
	t.Helper()
	if _, err := a.warmEngine(); err != nil {
		return // This host cannot boot a machine; the artifact error below covers it.
	}
	if _, err := a.browser(); err != nil {
		t.Fatalf("browser with the warm path available: %v, want a renderer", err)
	}
}

// TestWarmEngineLauncherNeedsNoArtifact is the blocker the analyzer found: the
// warm launcher must reach the renderer while no artifact exists on the host.
func TestWarmEngineLauncherNeedsNoArtifact(t *testing.T) {
	inTempHome(t)
	a := newApp(&bytes.Buffer{}, &bytes.Buffer{}, strings.NewReader(""))
	a.cfg.KitesurfArtifact = filepath.Join(t.TempDir(), "absent.smolmachine")
	if runtime.GOOS == "linux" {
		if _, err := os.Stat("/dev/kvm"); err != nil {
			t.Skip("no /dev/kvm: the warm machine cannot boot here")
		}
	}
	if _, err := exec.LookPath("smolvm"); err != nil {
		t.Skip("smolvm is not on PATH")
	}
	w, werr := a.warmEngine()
	if werr != nil {
		t.Fatalf("warmEngine: %v", werr)
	}
	_ = w
	r := rendererOrFail(t, a)
	if r.Launcher == nil {
		t.Fatalf("renderer = %+v, want the warm launcher", r)
	}
	if r.Artifact != "" {
		t.Fatalf("Artifact = %q, want empty: the warm path needs no artifact", r.Artifact)
	}
	if !r.Available() {
		t.Fatal("Available() = false for a renderer with only a launcher")
	}

	a.cfg.NoWarmEngine = true
	if _, err := a.browser(); err == nil || !strings.Contains(err.Error(), "engine unavailable") {
		t.Fatalf("--no-warm-engine without an artifact: err = %v, want the artifact error", err)
	}
}

// rendererOrFail builds the renderer or fails the test.
func rendererOrFail(t *testing.T, a *app) *browser.Renderer {
	t.Helper()
	r, err := a.browser()
	if err != nil {
		t.Fatalf("browser: %v", err)
	}
	return r
}

// TestCredFingerprintOfACodeHostToken covers T014: the token value alone decides
// the entry, whatever authentication header the kind sends, and no part of the
// value reaches the fingerprint.
func TestCredFingerprintOfACodeHostToken(t *testing.T) {
	t.Parallel()
	const token = "glpat-sentinel-value"
	gitlab := credFingerprintWith(nil, nil, &fetch.Entry{Kind: fetch.KindGitLab, Token: token, Source: "env:JGET_WORK_TOKEN"})
	if again := credFingerprintWith(nil, nil, &fetch.Entry{Kind: fetch.KindGitLab, Token: token}); again != gitlab {
		t.Fatalf("one token, two source labels, two fingerprints: %q then %q", gitlab, again)
	}
	if strings.Contains(gitlab, token) || strings.Contains(gitlab, "glpat") {
		t.Fatalf("fingerprint %q carries the token", gitlab)
	}
	if other := credFingerprintWith(nil, nil, &fetch.Entry{Kind: fetch.KindGitLab, Token: "glpat-other"}); other == gitlab {
		t.Fatalf("two tokens share the fingerprint %q", gitlab)
	}
	if github := credFingerprintWith(nil, nil, &fetch.Entry{Kind: fetch.KindGitHub, Token: token}); github == gitlab {
		t.Fatalf("two kinds share the fingerprint %q", gitlab)
	}
	if anon := credFingerprintWith(nil, nil, &fetch.Entry{Kind: fetch.KindGitLab}); anon == gitlab {
		t.Fatalf("an anonymous read shares the fingerprint %q", gitlab)
	}
}

// TestCredFingerprintSeparatesAuthValues covers FR-022: two tokens must never
// share an archive entry, and the value itself must never reach the fingerprint.
func TestCredFingerprintSeparatesAuthValues(t *testing.T) {
	t.Parallel()
	bearer := func(value string) http.Header {
		return http.Header{"Authorization": {value}}
	}
	first := credFingerprint(bearer("Bearer alpha"), nil)
	if again := credFingerprint(bearer("Bearer alpha"), nil); again != first {
		t.Fatalf("fingerprint of one value is not stable: %q then %q", first, again)
	}
	if other := credFingerprint(bearer("Bearer beta"), nil); other == first {
		t.Fatalf("two bearer tokens share the fingerprint %q", first)
	}
	if basic := credFingerprint(bearer("Basic dXNlcjp0b2tlbg=="), nil); basic == first {
		t.Fatalf("basic and bearer share the fingerprint %q", basic)
	}
	if strings.Contains(strings.ToLower(first), "alpha") {
		t.Fatalf("fingerprint %q carries the value", first)
	}
	if anon := credFingerprint(nil, nil); anon == first {
		t.Fatalf("an anonymous request shares the fingerprint %q", first)
	}
	// Cookie names still count, so a session and a token never collide.
	if withCookie := credFingerprint(bearer("Bearer alpha"), []*http.Cookie{{Name: "sid"}}); withCookie == first {
		t.Fatalf("a cookie name no longer changes the fingerprint %q", first)
	}
}

// TestConfluenceAuthRefusalNamesTheEntry covers FR-014: a 401 or 403 page answer
// exits 3 with the page URL and the entry to fix, stores nothing, and prints no
// secret. Every other host keeps the generic message.
// authRefusalCase is one row of TestConfluenceAuthRefusalNamesTheEntry.
type authRefusalCase struct {
	name       string
	status     int
	settings   string
	configured bool
	want       []string
}

func TestConfluenceAuthRefusalNamesTheEntry(t *testing.T) {
	cases := []authRefusalCase{
		{
			name:   "no entry yet",
			status: http.StatusUnauthorized,
			want:   []string{"URL shape", "[[confluence.instances]]", ".jget/settings.toml"},
		},
		{
			name:       "named entry",
			status:     http.StatusForbidden,
			settings:   "[[confluence.instances]]\nurl = \"%s\"\nname = \"wiki\"\ntoken = \"refused-token\"\n",
			configured: true,
			want:       []string{"authentication", `entry "wiki"`, ".jget/settings.toml"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { checkAuthRefusal(t, tc) })
	}
}

func checkAuthRefusal(t *testing.T, tc authRefusalCase) {
	home := inTempHome(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(tc.status)
	}))
	defer srv.Close()
	if tc.settings != "" {
		project := filepath.Join(home, "project")
		settingsFixture(t, project, fmt.Sprintf(tc.settings, srv.URL), 0o600)
		t.Chdir(project)
	}
	page := srv.URL + "/spaces/DOC/pages/1/Release+Runbook"
	code, out, errOut := runAgain(t, "fetch", page)
	if code != int(errs.Network) {
		t.Fatalf("exit = %d, want %d: %s", code, errs.Network, errOut)
	}
	if out != "" {
		t.Fatalf("payload written on a refused page: %q", out)
	}
	for _, want := range append([]string{page}, tc.want...) {
		if !strings.Contains(errOut, want) {
			t.Fatalf("stderr = %q, want %q", errOut, want)
		}
	}
	if strings.Contains(errOut, "authentication") != tc.configured {
		t.Fatalf("stderr = %q, want the authentication wording only for a configured instance", errOut)
	}
	if strings.Contains(errOut, "refused-token") {
		t.Fatalf("the message names the secret: %q", errOut)
	}
	if stored := archiveFiles(t, filepath.Join(home, "data", "jget", "archive")); stored != "" {
		t.Fatalf("a refused page was stored: %s", stored)
	}
}

// TestGenericHostKeepsTheGenericStatusMessage pins the other half of FR-014: a
// host that is no Confluence instance hears nothing about instance entries.
func TestGenericHostKeepsTheGenericStatusMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	code, _, errOut := runCLI(t, "fetch", srv.URL)
	if code != int(errs.Network) {
		t.Fatalf("exit = %d, want %d: %s", code, errs.Network, errOut)
	}
	if strings.Contains(errOut, "confluence") {
		t.Fatalf("stderr = %q, want the generic message", errOut)
	}
}

// TestConfluenceProviderInEveryFormat covers FR-023: JSON, JSONL and front matter
// all name the Confluence path.
func TestConfluenceProviderInEveryFormat(t *testing.T) {
	inTempHome(t)
	srv := httptest.NewServer(confluenceAnswer("Release Runbook", &headerLog{}))
	defer srv.Close()
	page := srv.URL + "/spaces/DOC/pages/1/Release+Runbook"
	checkJSONProvider(t, page)
	checkJSONLProvider(t, page)
	checkFrontMatterProvider(t, page)
}

// checkJSONProvider asserts the printed envelope carries the provider name.
func checkJSONProvider(t *testing.T, page string) {
	t.Helper()
	code, out, errOut := runAgain(t, "fetch", page, "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("json exit = %d, stderr = %s", code, errOut)
	}
	var env output.Envelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}
	if env.Provider != "confluence" {
		t.Fatalf("json provider = %q, want confluence", env.Provider)
	}
}

// checkJSONLProvider asserts the single JSONL line carries the provider name.
func checkJSONLProvider(t *testing.T, page string) {
	t.Helper()
	code, out, errOut := runAgain(t, "fetch", page, "--format=jsonl")
	if code != int(errs.OK) {
		t.Fatalf("jsonl exit = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, `"provider":"confluence"`) {
		t.Fatalf("jsonl line = %q, want the provider", out)
	}
}

// checkFrontMatterProvider asserts --meta names the provider above the body.
func checkFrontMatterProvider(t *testing.T, page string) {
	t.Helper()
	code, out, errOut := runAgain(t, "fetch", page, "--meta")
	if code != int(errs.OK) {
		t.Fatalf("meta exit = %d, stderr = %s", code, errOut)
	}
	head, _, ok := strings.Cut(out, "\n---\n")
	if !ok {
		t.Fatalf("no front matter block:\n%s", out)
	}
	if !strings.Contains(head, "provider: confluence") {
		t.Fatalf("front matter = %q, want the provider", head)
	}
}

func TestFetchSelectionPreflight(t *testing.T) {
	inTempHome(t)
	for _, flags := range [][]string{{"--toc", "--toc"}, {"--toc", "--lines=2"}, {"--lines="}, {"--section="}, {"--lines=0"}, {"--section=x", "--section=y"}, {"--toc", "--raw-html"}, {"--toc", "--diff"}, {"--toc", "--focus=x"}, {"--toc", "--route-only"}, {"--lines=1", "--json-path=x"}} {
		code, out, _ := runAgain(t, append([]string{"fetch", "./missing.html"}, flags...)...)
		if code != 2 || out != "" {
			t.Errorf("%v returned %d %q", flags, code, out)
		}
	}
	t.Setenv("JGET_GUARD_BYPASS", "1")
	if code, _, _ := runAgain(t, "fetch", "./missing.html", "--toc"); code != 2 {
		t.Fatal(code)
	}
	for _, name := range []string{"context", "submit"} {
		if code, _, diag := runAgain(t, name, "--lines=1"); code != 2 || !strings.Contains(diag, "unknown flag: --lines") {
			t.Error(name)
		}
	}
}

func TestFetchSelectionOutput(t *testing.T) {
	inTempHome(t)
	page := strings.Replace(pageHTML, "</article>", `<h2>Late</h2><p>Unicode: 世界</p><p hidden>private canary</p></article>`, 1)
	srv, _ := fixture(t, page, "text/html")
	code, body, _ := runAgain(t, "fetch", srv.URL, "--section=Late", "--max-tokens=1", "--format=json", "--no-cache")
	var cut output.Envelope
	if code != 0 || json.Unmarshal([]byte(body), &cut) != nil || !cut.Truncated || strings.Contains(cut.Markdown, "世界") {
		t.Fatal(code, body)
	}
	for _, format := range []string{"json", "jsonl", "md"} {
		code, out, diag := runAgain(t, "fetch", srv.URL, "--section=Late", "--format="+format, "--meta", "--max-tokens=16", "--no-cache", "--cookie=sid=one")
		if code != 0 || !strings.Contains(out, "世界") || !strings.Contains(diag, "guard") || !strings.Contains(diag, "ingest=1") || strings.Contains(diag, "private canary") {
			t.Fatalf("%d: %s %s", code, out, diag)
		}
		if format == "md" {
			continue
		}
		var env output.Envelope
		if json.Unmarshal([]byte(out), &env) != nil || env.CredentialSource != credExplicit || env.Guard == nil || env.Guard.Empty() || env.Truncated || env.Tokens != textcap.Tokens(env.Markdown) || strings.Contains(env.Markdown, "spade") {
			t.Fatal(out)
		}
	}
}

func TestFetchSelectionDestinations(t *testing.T) {
	home := inTempHome(t)
	root := filepath.Join(home, "archive")
	t.Setenv("JGET_ARCHIVE_DIR", root)
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(home, "link")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	src := "file://" + writeFixture(t, "a.html", webPage+"<p hidden>canary</p>")
	dest := filepath.Join(home, "out")
	code, out, diag := runAgain(t, "fetch", src, "--lines=1:", "--max-tokens=1", "-o", dest)
	if code != 0 || out != "" || !strings.Contains(diag, "ingest=1") || strings.Contains(diag, "canary") {
		t.Fatal(code, diag)
	}
	data, err := os.ReadFile(dest)
	if err != nil || !strings.Contains(string(data), "archive stays untouched") {
		t.Fatal(err, string(data))
	}
	for _, file := range []string{dest, filepath.Join(root, "new"), filepath.Join(alias, "new")} {
		if code, _, _ := runAgain(t, "fetch", src, "--toc", "-o", file); code != 2 {
			t.Errorf("accepted %q: %d", file, code)
		}
	}
}
