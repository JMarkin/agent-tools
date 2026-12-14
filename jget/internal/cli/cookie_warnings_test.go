package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	cookiespkg "git.jmarkin.ru/jmarkin/agent-tools/jget/internal/cookies"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
)

// The warning shapes sweetcookie produces on this machine and on a locked store.
const (
	safariDenied = "sweetcookie: Safari read failed: open /Users/x/Library/Cookies/Cookies.binarycookies: operation not permitted"
	chromeLocked = "sweetcookie: failed to read Chrome cookies: database is locked"
	chromeBroken = "sweetcookie: failed to decrypt Chrome cookies: cipher: message authentication failed"
)

// stubCookies replaces the browser reader for the length of one test.
func stubCookies(t *testing.T, src *cookiespkg.Source) {
	t.Helper()
	old := cookieLoader
	cookieLoader = func(context.Context, cookiespkg.Options) (*cookiespkg.Source, error) {
		return src, nil
	}
	t.Cleanup(func() { cookieLoader = old })
}

// cookieSource builds a load result with one usable cookie.
func cookieSource(warnings ...string) *cookiespkg.Source {
	return &cookiespkg.Source{
		Browser:  "auto",
		Cookies:  []cookiespkg.Cookie{{Name: "sid", Value: "v", Domain: "127.0.0.1", Path: "/"}},
		Warnings: warnings,
	}
}

// emptySource builds a load result with warnings and no cookie at all.
func emptySource(warnings ...string) *cookiespkg.Source {
	src := cookieSource(warnings...)
	src.Cookies = nil
	return src
}

func TestReadFailureStaysQuietByDefault(t *testing.T) {
	srv, _ := fixture(t, pageHTML, "text/html; charset=utf-8")
	stubCookies(t, cookieSource(safariDenied))
	code, out, errOut := runCLI(t, "fetch", srv.URL)
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if errOut != "" {
		t.Fatalf("stderr = %q, want nothing without --verbose", errOut)
	}
	if !strings.Contains(out, "# Garden tools") {
		t.Fatalf("payload missing:\n%s", out)
	}
}

func TestReadFailureIsOneInfoLineWithVerbose(t *testing.T) {
	srv, _ := fixture(t, pageHTML, "text/html; charset=utf-8")
	stubCookies(t, cookieSource(safariDenied))
	code, out, errOut := runCLI(t, "fetch", srv.URL, "--verbose")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if want := "jget: info: Safari read failed (operation not permitted)\n"; strings.Count(errOut, want) != 1 {
		t.Fatalf("stderr = %q, want exactly one %q", errOut, want)
	}
	for _, want := range []string{"jget: info: fetch ", "jget: info: credential resolution started\n", "jget: info: credential resolution succeeded\n"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr = %q, missing operation log %q", errOut, want)
		}
	}
	if !strings.Contains(out, "# Garden tools") {
		t.Fatalf("payload missing:\n%s", out)
	}
}

func TestVerboseEnvMatchesTheFlag(t *testing.T) {
	srv, _ := fixture(t, pageHTML, "text/html; charset=utf-8")
	stubCookies(t, cookieSource(safariDenied))
	t.Setenv("JGET_VERBOSE", "1")
	code, out, errOut := runCLI(t, "fetch", "--no-cache", srv.URL)
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	t.Setenv("JGET_VERBOSE", "")
	flagCode, flagOut, flagErr := runCLI(t, "fetch", "--no-cache", srv.URL, "--verbose")
	if flagCode != code || flagOut != out || flagErr != errOut {
		t.Fatalf("env and flag differ: exit %d/%d, stdout %q/%q, stderr %q/%q", code, flagCode, out, flagOut, errOut, flagErr)
	}
	if want := "jget: info: Safari read failed (operation not permitted)\n"; strings.Count(errOut, want) != 1 {
		t.Fatalf("stderr = %q, want exactly one %q", errOut, want)
	}
}

func TestNoCookiesAndAReadFailurePrintOneWarn(t *testing.T) {
	srv, _ := fixture(t, pageHTML, "text/html; charset=utf-8")
	stubCookies(t, emptySource(safariDenied))
	code, _, errOut := runCLI(t, "fetch", srv.URL)
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	want := "jget: warn: no browser cookies available: Safari read failed (operation not permitted)\n"
	if errOut != want {
		t.Fatalf("stderr = %q, want %q", errOut, want)
	}
}

func TestTwoReadFailuresPrintOneLine(t *testing.T) {
	srv, _ := fixture(t, pageHTML, "text/html; charset=utf-8")
	stubCookies(t, emptySource(safariDenied, chromeLocked))
	code, _, errOut := runCLI(t, "fetch", srv.URL)
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if got := strings.Count(errOut, "\n"); got != 1 {
		t.Fatalf("stderr has %d lines, want one:\n%s", got, errOut)
	}
	for _, want := range []string{
		"no browser cookies available: ",
		"Safari read failed (operation not permitted)",
		"failed to read Chrome cookies (database is locked)",
	} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("stderr = %q, misses %q", errOut, want)
		}
	}
}

func TestDecryptFailureStillWarns(t *testing.T) {
	srv, _ := fixture(t, pageHTML, "text/html; charset=utf-8")
	stubCookies(t, cookieSource(chromeBroken))
	code, _, errOut := runCLI(t, "fetch", srv.URL)
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if want := "jget: warn: " + chromeBroken + "\n"; errOut != want {
		t.Fatalf("stderr = %q, want %q", errOut, want)
	}
}

func TestVerboseLeavesStdoutAlone(t *testing.T) {
	srv, _ := fixture(t, pageHTML, "text/html; charset=utf-8")
	stubCookies(t, cookieSource(safariDenied))
	quietCode, quietOut, _ := runCLI(t, "fetch", "--no-cache", srv.URL)
	loudCode, loudOut, loudErr := runCLI(t, "fetch", "--no-cache", "--verbose", srv.URL)
	if quietCode != int(errs.OK) || loudCode != int(errs.OK) {
		t.Fatalf("exit = %d and %d, want 0", quietCode, loudCode)
	}
	if quietOut != loudOut {
		t.Fatalf("stdout changed with --verbose:\n%q\n%q", quietOut, loudOut)
	}
	if !strings.Contains(loudErr, "jget: info: ") {
		t.Fatalf("stderr = %q, want the info line", loudErr)
	}
}

func TestVerboseAddsNoEnvelopeFields(t *testing.T) {
	srv, _ := fixture(t, pageHTML, "text/html; charset=utf-8")
	stubCookies(t, cookieSource(safariDenied))
	_, quietOut, _ := runCLI(t, "fetch", "--format=json", "--no-cache", srv.URL)
	_, loudOut, _ := runCLI(t, "fetch", "--format=json", "--no-cache", "--verbose", srv.URL)
	quiet, loud := envelopeKeys(t, quietOut), envelopeKeys(t, loudOut)
	// elapsed_ms is omitempty and a fast run may carry it in one output only.
	delete(quiet, "elapsed_ms")
	delete(loud, "elapsed_ms")
	if len(quiet) != len(loud) {
		t.Fatalf("key sets differ: %v vs %v", quiet, loud)
	}
	for key := range quiet {
		if _, ok := loud[key]; !ok {
			t.Fatalf("--verbose dropped %q", key)
		}
	}
	if _, ok := loud["verbose"]; ok {
		t.Fatal("--verbose leaked into the envelope")
	}
}

// secretCookieValue stands in for a real session token: it must never be printed.
const secretCookieValue = "s3cr3t-cookie-value"

// TestCookieFailureWarnsButKeepsRendering pins FR-032, FR-041 and SC-005: a warning
// from the store leaves the exit code alone, the render proceeds, and no value escapes.
func TestCookieFailureWarnsButKeepsRendering(t *testing.T) {
	previous := browserFactory
	browserFactory = func() fetch.Browser { return stubBrowser{html: pageHTML} }
	t.Cleanup(func() { browserFactory = previous })

	src := cookieSource(chromeBroken)
	src.Cookies[0].Value = secretCookieValue
	stubCookies(t, src)

	srv, _ := fixture(t, thinHTML, "text/html")
	code, out, errOut := runCLI(t, "fetch", srv.URL, "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if want := "jget: warn: " + chromeBroken; !strings.Contains(errOut, want) {
		t.Fatalf("stderr = %q, want the warning %q", errOut, want)
	}
	var env output.Envelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}
	if env.ResolvedMode != output.ModeBrowser {
		t.Fatalf("mode = %q, want the render to go ahead", env.ResolvedMode)
	}
	if strings.Contains(out, secretCookieValue) || strings.Contains(errOut, secretCookieValue) {
		t.Fatalf("a cookie value reached the output:\nstdout: %s\nstderr: %s", out, errOut)
	}
}

// envelopeKeys decodes one JSON envelope into its key set.
func envelopeKeys(t *testing.T, raw string) map[string]bool {
	t.Helper()
	var env map[string]any
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, raw)
	}
	keys := make(map[string]bool, len(env))
	for key := range env {
		keys[key] = true
	}
	return keys
}
