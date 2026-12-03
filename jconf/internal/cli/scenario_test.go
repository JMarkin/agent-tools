package cli

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// The opt-in live check reads these; unset means the live scenario skips (FR-019).
const (
	liveURLEnv   = "JCONF_TEST_URL"
	liveTokenEnv = "JCONF_TEST_TOKEN"
)

// liveSkipReason is empty when the owner provided a live instance, else the skip line.
func liveSkipReason() string {
	for _, name := range []string{liveURLEnv, liveTokenEnv} {
		if os.Getenv(name) == "" {
			return name + " unset: live scenario skipped"
		}
	}
	return ""
}

// isolated starts a fake instance and points a config file with a file token at it.
func isolated(t *testing.T, handler http.Handler, token string) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	writeConfig(t, fmt.Sprintf("default = \"unit\"\n\n[targets.unit]\nurl = %q\ntimeout = \"5s\"\ntoken = %q\n",
		srv.URL, token))
	t.Setenv(config.TokenEnv("unit"), "")
}

// TestScenarioCLIAuthFailure covers US4-1 at the exit-code level: a rejected token is errs.Auth,
// prints nothing on stdout, and no credential reaches either stream.
func TestScenarioCLIAuthFailure(t *testing.T) {
	const token = "pw-shaped-seed-4f7c2a9e"
	isolated(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		failJSON(w, http.StatusUnauthorized, "token rejected")
	}), token)

	code, stdout, stderr := run(t, "page", "get", "1")
	if code != int(errs.Auth) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Auth, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty on a failure", stdout)
	}
	wantContains(t, "stderr", stderr, "401", "token rejected")
	if strings.Contains(stdout+stderr, token) {
		t.Fatalf("credential leaked into the output: %q", stdout+stderr)
	}
}

// TestScenarioCLIResponseOverLimit covers US4-4 at the exit-code level: a body past the cap is
// errs.Upstream, and the message names the cap, not the body.
func TestScenarioCLIResponseOverLimit(t *testing.T) {
	isolated(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, strings.Repeat("a", 1<<20+64))
	}), "s3cr3t")

	code, stdout, stderr := run(t, "page", "get", "1")
	if code != int(errs.Upstream) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Upstream, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty on a failure", stdout)
	}
	wantContains(t, "stderr", stderr, "cap")
}

// TestLiveScenarioSearch is the opt-in live check: it needs a real instance and token and skips
// otherwise, so the default suite runs with no network and no credentials.
func TestLiveScenarioSearch(t *testing.T) {
	if reason := liveSkipReason(); reason != "" {
		t.Skip(reason)
	}
	writeConfig(t, fmt.Sprintf("default = \"live\"\n\n[targets.live]\nurl = %q\ntimeout = \"30s\"\n",
		strings.TrimSuffix(os.Getenv(liveURLEnv), "/")))
	t.Setenv(config.TokenEnv("live"), os.Getenv(liveTokenEnv))

	code, stdout, stderr := run(t, "search", "--cql", "type=page", "--limit", "1")
	if code != int(errs.OK) {
		t.Fatalf("live search exit = %d (%q)", code, stderr)
	}
	t.Logf("live search answered %d bytes", len(stdout))
}

// TestLiveScenarioSkipsWithoutItsEnvironment pins FR-019: a half-configured or empty environment
// makes the live check skip instead of failing the offline suite.
func TestLiveScenarioSkipsWithoutItsEnvironment(t *testing.T) {
	cases := map[string]struct{ url, token string }{
		"nothing set": {"", ""},
		"no token":    {"https://wiki.example.com", ""},
		"no url":      {"", "token"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv(liveURLEnv, tc.url)
			t.Setenv(liveTokenEnv, tc.token)
			if reason := liveSkipReason(); reason == "" {
				t.Fatal("live scenario would run without a live instance")
			}
		})
	}
}
