package cli

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// writeConfig stores one config file and points JCONF_CONFIG at it.
func writeConfig(t *testing.T, body string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvPath, path)
}

// TestNewClientPicksTarget covers FR-003: --target wins over the file's default.
func TestNewClientPicksTarget(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	page := pageFixture("1", "Runbook", storageBody)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("Authorization"))
		mu.Unlock()
		writeJSON(w, page)
	}))
	t.Cleanup(srv.Close)
	writeConfig(t, fmt.Sprintf("default = \"alpha\"\n\n[targets.alpha]\nurl = %q\n\n[targets.beta]\nurl = %q\n",
		srv.URL, srv.URL))
	t.Setenv("JCONF_ALPHA_TOKEN", "alpha-token")
	t.Setenv("JCONF_BETA_TOKEN", "beta-token")

	if code, _, stderr := run(t, "page", "get", "1"); code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if code, _, stderr := run(t, "page", "get", "1", "--target", "beta"); code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 || seen[0] != "Bearer alpha-token" || seen[1] != "Bearer beta-token" {
		t.Fatalf("tokens = %v, want the default then the --target one", seen)
	}
}

// TestTokenFlagBeatsTheEnv covers the explicit source: --token wins over the environment.
func TestTokenFlagBeatsTheEnv(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	page := pageFixture("1", "Runbook", storageBody)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("Authorization"))
		mu.Unlock()
		writeJSON(w, page)
	}))
	t.Cleanup(srv.Close)
	writeConfig(t, fmt.Sprintf("default = \"unit\"\n\n[targets.unit]\nurl = %q\ntoken = \"from-file\"\n", srv.URL))
	t.Setenv("JCONF_UNIT_TOKEN", "from-env")

	if code, _, stderr := run(t, "page", "get", "1", "--token", "from-flag"); code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 1 || seen[0] != "Bearer from-flag" {
		t.Fatalf("tokens = %v, want the --token one", seen)
	}
}

// TestNewClientTimeout covers the target timeout and the --timeout override.
func TestNewClientTimeout(t *testing.T) {
	page := pageFixture("1", "Runbook", storageBody)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(150 * time.Millisecond)
		writeJSON(w, page)
	}))
	t.Cleanup(srv.Close)
	writeConfig(t, fmt.Sprintf("default = \"unit\"\n\n[targets.unit]\nurl = %q\ntimeout = \"20ms\"\n", srv.URL))
	t.Setenv("JCONF_UNIT_TOKEN", "token")

	if code, _, stderr := run(t, "page", "get", "1"); code != int(errs.Upstream) {
		t.Fatalf("code = %d, want %d for the 20ms target timeout (%q)", code, errs.Upstream, stderr)
	}
	if code, _, stderr := run(t, "page", "get", "1", "--timeout", "5s"); code != int(errs.OK) {
		t.Fatalf("code = %d, want %d with --timeout 5s (%q)", code, errs.OK, stderr)
	}
}

// TestNewClientErrors covers the config and target failures of one read.
func TestNewClientErrors(t *testing.T) {
	const url = "https://wiki.example.com"
	cases := map[string]struct {
		config string
		args   []string
		code   errs.Code
		want   string
	}{
		"malformed config": {
			config: "this is not toml {{{",
			code:   errs.Config, want: "parse config",
		},
		"target without token": {
			config: fmt.Sprintf("[targets.unit]\nurl = %q\n", url),
			code:   errs.Config, want: "no token",
		},
		"url not http": {
			config: "[targets.unit]\nurl = \"ftp://wiki.example.com\"\ntoken = \"t\"\n",
			code:   errs.Config, want: "http(s)",
		},
		"no default target": {
			config: fmt.Sprintf("[targets.alpha]\nurl = %q\n\n[targets.beta]\nurl = %q\n", url, url),
			code:   errs.Usage, want: "no target selected",
		},
		"unknown target": {
			config: fmt.Sprintf("[targets.unit]\nurl = %q\n", url),
			args:   []string{"--target", "other"},
			code:   errs.Usage, want: "unknown target",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			writeConfig(t, tc.config)
			t.Setenv("JCONF_ALPHA_TOKEN", "t")
			t.Setenv("JCONF_BETA_TOKEN", "t")
			code, stdout, stderr := run(t, append([]string{"page", "get", "1"}, tc.args...)...)
			if code != int(tc.code) {
				t.Fatalf("code = %d, want %d (%q)", code, tc.code, stderr)
			}
			if stdout != "" {
				t.Fatalf("stdout = %q, want empty on a failure", stdout)
			}
			wantContains(t, "stderr", stderr, tc.want)
		})
	}
}

func TestConfiguredTargetNeedsNoCredentials(t *testing.T) {
	writeConfig(t, `[targets.offline]
url="https://wiki.example.com"
token="{{env:JCONF_UNSET_FOR_TEST}}"
`)
	t.Setenv("JCONF_OFFLINE_TOKEN", "")
	t.Setenv("JCONF_UNSET_FOR_TEST", "")
	root := newRoot(os.Stderr)
	loc, err := locateFor(root)
	if err != nil {
		t.Fatal(err)
	}
	target, err := configuredTarget(root, loc)
	if err != nil || target.Name != "offline" {
		t.Fatalf("select target: %v", err)
	}
}

func TestConfiguredTargetSkipsVault(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unexpected Vault request") }))
	defer srv.Close()
	t.Setenv("VAULT_TOKEN", "fake")
	writeConfig(t, fmt.Sprintf(`[vault]
address=%q
[targets.offline]
url="https://wiki.example.com"
token="{{vault:kv/work#token}}"
`, srv.URL))
	root := newRoot(os.Stderr)
	loc, err := locateFor(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := configuredTarget(root, loc); err != nil {
		t.Fatal(err)
	}
}
