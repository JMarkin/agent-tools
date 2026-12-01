package cli

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser/engine"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser/warm"
	cookiespkg "git.jmarkin.ru/jmarkin/agent-tools/jget/internal/cookies"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

// Check statuses.
const (
	statusOK   = "ok"
	statusWarn = "warn"
	statusFail = "fail"
)

// Probe limits: a diagnostic that hangs is worse than one that says "no".
const (
	defaultCDP         = "http://127.0.0.1:9222"
	defaultCDPPort     = "9222"
	cdpDialTimeout     = 300 * time.Millisecond
	cookieProbeTimeout = 3 * time.Second
)

// benchIterations is the default number of timed runs per URL.
const benchIterations = 3

// Cookie probe verdicts, reported per browser.
const (
	cookieReady   = "ready"
	cookieMissing = "missing"
)

// probedBrowsers are the cookie stores doctor reports by name.
var probedBrowsers = []string{"chrome", "brave", "firefox", "safari", "edge"}

// validateURLs is the smoke suite. Tests replace it with a local fixture.
var validateURLs = []string{
	"https://example.com/",
	"https://go.dev/doc/",
	"https://developer.mozilla.org/en-US/docs/Web/HTTP",
	"https://www.rfc-editor.org/rfc/rfc9110.html",
}

// check is one diagnostic line.
type check struct {
	Name   string `json:"check"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

// doctorReport is the machine shape of `jget doctor`.
type doctorReport struct {
	Ready  bool    `json:"ready"`
	Checks []check `json:"checks"`
	Config string  `json:"config"`
}

// smokeResult is one line of `jget validate`.
type smokeResult struct {
	URL    string `json:"url"`
	OK     bool   `json:"ok"`
	Status int    `json:"status,omitempty"`
	Mode   string `json:"mode,omitempty"`
	Tokens int    `json:"tokens,omitempty"`
	MS     int64  `json:"elapsed_ms"`
	Detail string `json:"detail,omitempty"`
}

// benchResult is the median of the timed fetches of one URL.
type benchResult struct {
	URL        string  `json:"url"`
	Iterations int     `json:"iterations"`
	MedianMS   float64 `json:"median_ms"`
	MinMS      float64 `json:"min_ms"`
	MaxMS      float64 `json:"max_ms"`
}

// doctorCmd reports whether a plain fetch can run.
func (a *app) doctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Report whether a plain fetch can run",
		Args:  noArgs,
		RunE: a.run(func(cmd *cobra.Command, _ []string) error {
			return a.doctor(cmd.Context())
		}),
	}
}

// doctor renders the report and exits non-zero when a fetch cannot run.
func (a *app) doctor(ctx context.Context) error {
	report, err := a.diagnose(ctx)
	if err != nil {
		return err
	}
	if err := a.renderDoctor(report); err != nil {
		return err
	}
	if !report.Ready {
		return errs.New(errs.Unreadable, "jget cannot fetch: %s", firstFailure(report.Checks))
	}
	return nil
}

// diagnose collects every check in the documented order.
func (a *app) diagnose(ctx context.Context) (doctorReport, error) {
	config, err := a.redactedConfig()
	if err != nil {
		return doctorReport{}, err
	}
	checks := []check{
		versionCheck(),
		archiveCheck(a.cfg.ArchiveDir),
		stateCheck(a.cfg.StateDir),
		browserCheck(a.cfg.BrowserPath, a.cfg.KitesurfArtifact),
		a.engineCheck(ctx),
		cdpCheck(ctx, a.cfg.CDPURL),
		cookieCheck(ctx, a.cfg.Cookies, a.cfg.FirefoxProfile),
		proxyCheck(a.cfg.Proxy),
		guardCheck(a.cfg.GuardAction, a.cfg.GuardBypass),
		{Name: "config", Status: statusOK, Detail: "effective configuration below, secrets redacted"},
	}
	return doctorReport{Ready: ready(checks), Checks: checks, Config: config}, nil
}

// renderDoctor writes the report as a table or as one JSON object.
func (a *app) renderDoctor(report doctorReport) error {
	if a.cfg.Format == "json" || a.cfg.Format == "jsonl" {
		return a.writeJSON(report)
	}
	var b strings.Builder
	b.WriteString("| Check | Status | Detail |\n|---|---|---|\n")
	for _, c := range report.Checks {
		fmt.Fprintf(&b, "| %s | %s | %s |\n", c.Name, c.Status, c.Detail)
	}
	b.WriteString("\n```toml\n")
	b.WriteString(strings.TrimRight(report.Config, "\n"))
	b.WriteString("\n```\n")
	return a.writeString(b.String())
}

// versionCheck reports the binary, the toolchain and the platform.
func versionCheck() check {
	return check{
		Name:   "version",
		Status: statusOK,
		Detail: fmt.Sprintf("jget %s %s %s/%s", version, runtime.Version(), runtime.GOOS, runtime.GOARCH),
	}
}

// archiveCheck reports whether the archive root accepts a write.
func archiveCheck(dir string) check {
	if err := writable(dir); err != nil {
		return check{Name: "archive", Status: statusFail, Detail: dir + " is not writable: " + err.Error()}
	}
	return check{Name: "archive", Status: statusOK, Detail: dir + " is writable"}
}

// stateCheck reports the state directory and the session key.
func stateCheck(dir string) check {
	if err := writable(dir); err != nil {
		return check{Name: "state", Status: statusFail, Detail: dir + " is not writable: " + err.Error()}
	}
	if _, err := os.Stat(filepath.Join(dir, "session.key")); err != nil {
		return check{Name: "state", Status: statusWarn, Detail: dir + " has no session key yet, the first login creates it"}
	}
	return check{Name: "state", Status: statusOK, Detail: dir + " holds a session key"}
}

// browserCheck reports the render path this host would take.
func browserCheck(configured, artifactPath string) check {
	if configured != "" {
		return check{Name: "browser", Status: statusOK, Detail: configured}
	}
	exe, _ := os.Executable()
	preflight := engine.Preflight(exec.LookPath, kvmPresent, runtime.GOOS)
	artifact, err := engine.Resolve(artifactPath, filepath.Join(libconfig.CacheDir(), "jget"), exe)
	if err != nil {
		if preflight == nil {
			return check{Name: "browser", Status: statusOK, Detail: "warm engine machine, no artifact on this host"}
		}
		return check{Name: "browser", Status: statusWarn, Detail: oneLine(err.Error())}
	}
	if preflight != nil {
		return check{Name: "browser", Status: statusWarn, Detail: oneLine(preflight.Error())}
	}
	detail := artifact.Path + " engine " + kitesurfVersion + " (" + kitesurfDigest + ")"
	return check{Name: "browser", Status: statusOK, Detail: oneLine(detail)}
}

// oneLine keeps a diagnostics row on one line: the table is line-oriented.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// cdpCheck reports whether a DevTools endpoint answers.
// engineCheck reports the warm machine without booting, creating or stopping it:
// a status read, one short probe and the shared status text.
func (a *app) engineCheck(ctx context.Context) check {
	w, err := a.warmEngine()
	if err != nil {
		return check{Name: "engine", Status: statusWarn, Detail: "warm engine unavailable: " + oneLine(err.Error())}
	}
	rec, loadErr, healthy := w.Status(ctx)
	warn, detail := warm.Describe(rec, loadErr, warm.Config{Identity: w.Identity, Idle: w.Idle}, healthy, time.Now())
	if warn {
		return check{Name: "engine", Status: statusWarn, Detail: detail}
	}
	return check{Name: "engine", Status: statusOK, Detail: detail}
}

func cdpCheck(ctx context.Context, endpoint string) check {
	target := endpoint
	if target == "" {
		target = defaultCDP
	}
	host, err := dialHost(target)
	if err != nil {
		return check{Name: "cdp", Status: statusWarn, Detail: target + " is not a usable endpoint"}
	}
	ctx, cancel := context.WithTimeout(ctx, cdpDialTimeout)
	defer cancel()
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", host)
	if err != nil {
		return check{Name: "cdp", Status: statusWarn, Detail: "nothing listens on " + host}
	}
	if err := conn.Close(); err != nil {
		return check{Name: "cdp", Status: statusWarn, Detail: "cannot close the probe to " + host}
	}
	return check{Name: "cdp", Status: statusOK, Detail: host + " answers"}
}

// dialHost turns an endpoint into host:port.
func dialHost(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	if u.Host == "" {
		return "", fmt.Errorf("no host in %q", endpoint)
	}
	if u.Port() != "" {
		return u.Host, nil
	}
	return net.JoinHostPort(u.Hostname(), defaultCDPPort), nil
}

// cookieCheck probes each browser store by name and never reads a value out.
func cookieCheck(ctx context.Context, selected, firefoxProfile string) check {
	if selected == "none" {
		return check{Name: "cookies", Status: statusOK, Detail: "reading disabled by --cookies=none"}
	}
	ctx, cancel := context.WithTimeout(ctx, cookieProbeTimeout)
	defer cancel()
	states := make([]string, 0, len(probedBrowsers))
	anyReady := false
	for _, name := range probedBrowsers {
		state := cookieState(ctx, name, firefoxProfile)
		anyReady = anyReady || state == cookieReady
		states = append(states, name+": "+state)
	}
	status := statusWarn
	if anyReady {
		status = statusOK
	}
	return check{Name: "cookies", Status: status, Detail: strings.Join(states, ", ")}
}

// cookieState reports whether one store decrypts, without touching a value.
func cookieState(ctx context.Context, name, firefoxProfile string) string {
	source, err := cookiespkg.LoadGuarded(ctx, cookiespkg.Options{
		Browser:        name,
		AllHosts:       true,
		Timeout:        cookieProbeTimeout,
		FirefoxProfile: firefoxProfile,
	})
	if err != nil {
		return cookieMissing
	}
	for _, warning := range source.Warnings {
		if missingBrowser(warning) {
			return cookieMissing
		}
	}
	return cookieReady
}

// proxyCheck reports the proxy the client would use.
func proxyCheck(proxy string) check {
	if proxy == "" {
		return check{Name: "proxy", Status: statusOK, Detail: "direct connection"}
	}
	detail := redactProxy(proxy)
	if bypass := firstEnv("NO_PROXY", "no_proxy"); bypass != "" {
		detail += " (NO_PROXY=" + bypass + ")"
	}
	return check{Name: "proxy", Status: statusOK, Detail: detail}
}

// guardCheck reports which guard rules and action are active.
func guardCheck(action string, bypass bool) check {
	if bypass {
		return check{Name: "guard", Status: statusWarn, Detail: "bypass enabled, bodies are delivered unscanned"}
	}
	return check{Name: "guard", Status: statusOK, Detail: "built-in signatures active, action " + action}
}

// redactedConfig renders the resolved configuration with proxy credentials
// masked.
func (a *app) redactedConfig() (string, error) {
	masked := a.cfg
	masked.Proxy = redactProxy(a.cfg.Proxy)
	rendered, err := masked.Render()
	if err != nil {
		return "", errs.Wrap(errs.Failure, err, "render configuration")
	}
	return rendered, nil
}

// redactProxy hides the password of a proxy URL.
func redactProxy(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "<unparsable proxy>"
	}
	if u.User == nil {
		return raw
	}
	return u.Scheme + "://" + u.User.Username() + ":***@" + u.Host
}

// writable reports whether a directory accepts a new file.
func writable(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".doctor-*")
	if err != nil {
		return err
	}
	name := f.Name()
	if err := f.Close(); err != nil {
		return err
	}
	return os.Remove(name)
}

// ready reports whether a plain fetch can run.
func ready(checks []check) bool {
	for _, c := range checks {
		if c.Status == statusFail {
			return false
		}
	}
	return true
}

// firstFailure names the check that blocks a fetch.
func firstFailure(checks []check) string {
	for _, c := range checks {
		if c.Status == statusFail {
			return c.Name + ": " + c.Detail
		}
	}
	return "unknown reason"
}

// validateCmd runs the smoke suite.
func (a *app) validateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "validate",
		Short: "Run the built-in smoke suite against public URLs",
		Args:  noArgs,
		RunE: a.run(func(cmd *cobra.Command, _ []string) error {
			return a.doValidate(cmd.Context())
		}),
	}
}

// doValidate fetches every smoke URL and reports one line per check.
func (a *app) doValidate(ctx context.Context) error {
	f, err := a.newFetcher()
	if err != nil {
		return err
	}
	results := make([]smokeResult, 0, len(validateURLs))
	for _, rawURL := range validateURLs {
		results = append(results, a.smoke(ctx, f, rawURL))
	}
	if err := a.renderSmoke(results); err != nil {
		return err
	}
	if failed := countFailed(results); failed > 0 {
		return errs.New(errs.Failure, "%d of %d smoke checks failed", failed, len(results))
	}
	return nil
}

// smoke checks one URL of the suite.
func (a *app) smoke(ctx context.Context, f *fetch.Fetcher, rawURL string) smokeResult {
	start := time.Now()
	res, err := a.probeFetch(ctx, f, rawURL)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return smokeResult{URL: rawURL, Detail: err.Error(), MS: elapsed}
	}
	env := res.Envelope
	return smokeResult{URL: rawURL, OK: true, Status: env.Status, Mode: env.ResolvedMode, Tokens: env.Tokens, MS: elapsed}
}

// renderSmoke writes one line per check, or the JSON list.
func (a *app) renderSmoke(results []smokeResult) error {
	if a.cfg.Format == "json" || a.cfg.Format == "jsonl" {
		return a.writeJSON(results)
	}
	var b strings.Builder
	for _, r := range results {
		if !r.OK {
			fmt.Fprintf(&b, "fail  %s  %s\n", r.URL, r.Detail)
			continue
		}
		fmt.Fprintf(&b, "ok    %s  %d %s %d tokens %dms\n", r.URL, r.Status, r.Mode, r.Tokens, r.MS)
	}
	return a.writeString(b.String())
}

// countFailed counts the checks that did not pass.
func countFailed(results []smokeResult) int {
	failed := 0
	for _, r := range results {
		if !r.OK {
			failed++
		}
	}
	return failed
}

// benchCmd measures the wall time of repeated fetches.
func (a *app) benchCmd() *cobra.Command {
	var iterations int
	cmd := &cobra.Command{
		Use:               "bench <url>[,<url>...]",
		Short:             "Measure fetch wall time and report the median",
		Args:              exactlyOne("bench"),
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: a.run(func(cmd *cobra.Command, args []string) error {
			return a.doBench(cmd.Context(), args[0], iterations)
		}),
	}
	cmd.Flags().IntVar(&iterations, "iterations", benchIterations, "timed fetches per URL")
	return cmd
}

// doBench times every URL and reduces each series to a median.
func (a *app) doBench(ctx context.Context, raw string, iterations int) error {
	if iterations < 1 {
		return errs.New(errs.Usage, "bad --iterations %d, want 1 or more", iterations)
	}
	urls := splitList(raw)
	if len(urls) == 0 {
		return errs.New(errs.Usage, "bench needs at least one URL")
	}
	f, err := a.newFetcher()
	if err != nil {
		return err
	}
	results := make([]benchResult, 0, len(urls))
	for _, rawURL := range urls {
		measured, err := a.measure(ctx, f, rawURL, iterations)
		if err != nil {
			return err
		}
		results = append(results, measured)
	}
	return a.renderBench(results)
}

// measure times one URL and reduces the samples to a median.
func (a *app) measure(ctx context.Context, f *fetch.Fetcher, rawURL string, iterations int) (benchResult, error) {
	samples := make([]float64, 0, iterations)
	for range iterations {
		start := time.Now()
		if _, err := a.probeFetch(ctx, f, rawURL); err != nil {
			return benchResult{}, err
		}
		samples = append(samples, float64(time.Since(start).Microseconds())/1000)
	}
	sort.Float64s(samples)
	return benchResult{
		URL:        rawURL,
		Iterations: iterations,
		MedianMS:   median(samples),
		MinMS:      samples[0],
		MaxMS:      samples[len(samples)-1],
	}, nil
}

// median returns the middle sample, the upper one for an even count.
func median(sorted []float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[len(sorted)/2]
}

// renderBench writes the results as a table or as the JSON list.
func (a *app) renderBench(results []benchResult) error {
	if a.cfg.Format == "json" || a.cfg.Format == "jsonl" {
		return a.writeJSON(results)
	}
	var b strings.Builder
	b.WriteString("| URL | Iterations | Median ms | Min ms | Max ms |\n|---|---|---|---|---|\n")
	for _, r := range results {
		fmt.Fprintf(&b, "| %s | %d | %.1f | %.1f | %.1f |\n", r.URL, r.Iterations, r.MedianMS, r.MinMS, r.MaxMS)
	}
	return a.writeString(b.String())
}

// probeFetch fetches one URL through the resolved ladder and cache settings,
// without credentials, so a probe never touches a session or a browser profile.
func (a *app) probeFetch(ctx context.Context, f *fetch.Fetcher, rawURL string) (fetch.Result, error) {
	return f.Fetch(ctx, fetch.Options{
		URL:         rawURL,
		GuardAction: a.cfg.GuardAction,
		GuardBypass: a.cfg.GuardBypass,
		NoBrowser:   a.cfg.NoBrowser,
		NoCache:     a.cfg.NoCache,
		Refresh:     a.cfg.Refresh,
		MaxStale:    a.cfg.MaxStale.Duration,
		Offline:     a.cfg.Offline,
		NoArchive:   a.cfg.NoArchive,
		NoRaw:       a.cfg.NoRaw || !a.cfg.ArchiveRaw,
		ArchiveOn:   a.cfg.Archive,
	})
}
