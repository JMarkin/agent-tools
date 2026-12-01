//go:build live

// Package tests holds the live suite: real network, real engine artifact, the
// owner's host. The default suite never runs these (constitution V).
package tests

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/browser"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/cli"
)

// live URLs. The first three must render; the last two are known trouble and
// pin the failure behaviour rather than the content.
const (
	urlHackerNews = "https://news.ycombinator.com/"
	urlRIA        = "https://ria.ru/"
	urlRBC        = "https://www.rbc.ru/"
	urlAeroNews   = "https://www.aero-news.net/index.cfm?do=main.textpost&id=FC6696A7-6615-4A90-8C85-DD5DD190F4AA"
	urlWashPost   = "https://www.washingtonpost.com/politics/2026/11/21/trump-says-cornyn-blocked-judicial-pick-because-his-feelings-were-hurt/"
)

// artifact resolves the engine image or skips the test: a live run without it
// proves nothing about the render path.
func artifact(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "linux" {
		if _, err := os.Stat("/dev/kvm"); err != nil {
			t.Skip("no /dev/kvm: the engine machine cannot boot here")
		}
	}
	path := os.Getenv("JGET_KITESURF_ARTIFACT")
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Skipf("no home directory: %v", err)
		}
		path = filepath.Join(home, ".cache", "jget", "kitesurf.smolmachine")
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		t.Skipf("no engine artifact at %s (see quickstart.md)", path)
	}
	t.Setenv("JGET_KITESURF_ARTIFACT", path)
	return path
}

// run executes one jget command in-process and returns its output and duration.
func run(t *testing.T, args ...string) (code int, stdout, stderr string, elapsed time.Duration) {
	t.Helper()
	var out, errOut bytes.Buffer
	start := time.Now()
	code = cli.MainWithInput(args, &out, &errOut, strings.NewReader(""))
	return code, out.String(), errOut.String(), time.Since(start)
}

// engineProcs lists the processes whose command line runs this artifact.
func engineProcs(t *testing.T, artifactPath string) []string {
	t.Helper()
	entries, err := os.ReadDir("/proc")
	if err != nil {
		t.Skipf("cannot read /proc: %v", err)
	}
	var found []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "cmdline"))
		if err != nil {
			continue
		}
		cmd := strings.ReplaceAll(string(raw), "\x00", " ")
		if strings.Contains(cmd, artifactPath) && strings.Contains(cmd, " run ") {
			found = append(found, entry.Name()+": "+strings.TrimSpace(cmd))
		}
	}
	return found
}

// TestLiveRenderedPages covers the three sites that must render through the
// engine (TD001).
func TestLiveRenderedPages(t *testing.T) {
	artifact(t)
	cases := []struct {
		name   string
		url    string
		marker string
	}{
		{"hackernews", urlHackerNews, "Hacker News"},
		{"ria", urlRIA, "ria.ru"},
		{"rbc", urlRBC, "rbc.ru"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr, elapsed := run(t, "browser", tc.url)
			if code != 0 {
				t.Fatalf("exit = %d, stderr = %s", code, stderr)
			}
			if len(stdout) < 200 {
				t.Fatalf("only %d bytes rendered in %v", len(stdout), elapsed)
			}
			if !strings.Contains(stdout, tc.marker) {
				t.Fatalf("output lacks %q (first 200 bytes: %.200s)", tc.marker, stdout)
			}
		})
	}
}

// TestLiveDegradesInsteadOfHanging pins the budget behaviour on a page that
// does not settle (TD001, TD007).
func TestLiveDegradesInsteadOfHanging(t *testing.T) {
	artifact(t)
	code, stdout, stderr, elapsed := run(t, "browser", urlAeroNews)
	if elapsed > 120*time.Second {
		t.Fatalf("render took %v; the budget must bound it", elapsed)
	}
	if code == 0 && strings.TrimSpace(stdout) == "" {
		t.Fatalf("exit 0 with no output after %v; warnings: %s", elapsed, stderr)
	}
	t.Logf("code=%d elapsed=%v bytes=%d stderr=%.200s", code, elapsed, len(stdout), stderr)
}

// TestLiveEngineErrorIsNotContent is the WaPo case from TD004: the engine's own
// error line must never reach the caller as the document.
func TestLiveEngineErrorIsNotContent(t *testing.T) {
	artifact(t)
	_, stdout, stderr, elapsed := run(t, "browser", urlWashPost)
	both := stdout + "\n" + stderr
	if strings.Contains(stdout, "egress timeout") {
		t.Fatalf("the engine error became the document after %v: %.200s", elapsed, stdout)
	}
	if strings.Contains(both, "kitesurf: ") && strings.Contains(stdout, "kitesurf: ") {
		t.Fatalf("engine text on stdout: %.200s", stdout)
	}
	t.Logf("elapsed=%v bytes=%d", elapsed, len(stdout))
}

// TestLiveWarmRenderTiming records SC-001: the engine, once extracted, keeps a
// render well under the budget.
func TestLiveWarmRenderTiming(t *testing.T) {
	artifact(t)
	if code, _, stderr, elapsed := run(t, "browser", urlHackerNews); code != 0 {
		t.Fatalf("warm-up failed: exit %d, %s (after %v)", code, stderr, elapsed)
	}
	code, stdout, stderr, elapsed := run(t, "browser", urlHackerNews)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr)
	}
	if elapsed > 60*time.Second {
		t.Fatalf("warm render took %v, want it bounded well under the fetch timeout", elapsed)
	}
	if len(stdout) < 200 {
		t.Fatalf("warm render produced %d bytes", len(stdout))
	}
	t.Logf("warm render: %v, %d bytes", elapsed, len(stdout))
}

// TestLiveSIGINTLeavesNothing covers TD002: a cancelled render must take its
// machine with it.
func TestLiveSIGINTLeavesNothing(t *testing.T) {
	path := artifact(t)
	launcher := &browser.Launcher{Artifact: path}
	ctx, cancel := context.WithCancel(context.Background())
	url, stop, err := launcher.Start(ctx)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if !strings.HasPrefix(url, "ws://") {
		t.Fatalf("endpoint = %q", url)
	}
	if procs := engineProcs(t, path); len(procs) == 0 {
		t.Fatal("no engine process while the machine is up")
	}
	cancel()
	stop()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if len(engineProcs(t, path)) == 0 {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("engine survived cancellation: %v", engineProcs(t, path))
}

// TestLiveCookiesReachTheEngine covers TD003: cookies injected over CDP must be
// sent by the page request inside the machine. httpbin echoes them back.
func TestLiveCookiesReachTheEngine(t *testing.T) {
	artifact(t)
	renderer := &browser.Renderer{
		Artifact: os.Getenv("JGET_KITESURF_ARTIFACT"),
		Timeout:  90 * time.Second,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	const value = "jget-live-cookie"
	cookies := []*http.Cookie{{Name: "jget_live", Value: value, Domain: "httpbin.org", Path: "/"}}
	html, err := renderer.Render(ctx, "https://httpbin.org/cookies", cookies)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(string(html), value) {
		t.Fatalf("the engine session did not carry the cookie (got %d bytes)", len(html))
	}
}

// TestLiveNoMachinesLeft covers SC-003 in the cheap direction: a bounded number
// of renders must not leave a machine behind. Needs smolvm on PATH.
func TestLiveNoMachinesLeft(t *testing.T) {
	artifact(t)
	bin, err := exec.LookPath("smolvm")
	if err != nil {
		t.Skip("smolvm is not on PATH; the stub owns the machine, so this check needs the CLI")
	}
	for range 3 {
		if code, _, stderr, _ := run(t, "browser", urlHackerNews); code != 0 {
			t.Fatalf("render failed: %s", stderr)
		}
	}
	out, err := exec.Command(bin, "machine", "ls").CombinedOutput()
	if err != nil {
		t.Fatalf("smolvm machine ls: %v (%s)", err, out)
	}
	if !strings.Contains(string(out), "No machines found") {
		t.Fatalf("machines left behind: %s", out)
	}
}

// TestLiveLocalBrowserPath covers TD008: the explicit fallback is measured once
// on a host that has Chrome. Skipped everywhere else.
func TestLiveLocalBrowserPath(t *testing.T) {
	path := os.Getenv("JGET_LIVE_CHROME")
	if path == "" {
		t.Skip("set JGET_LIVE_CHROME to a chrome-family binary to measure the fallback")
	}
	code, stdout, stderr, elapsed := run(t, "browser", urlHackerNews, "--browser-path", path)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr)
	}
	if !strings.Contains(stdout, "Hacker News") {
		t.Fatalf("fallback produced %d bytes in %v", len(stdout), elapsed)
	}
	t.Logf("local browser: %v, %d bytes", elapsed, len(stdout))
}
