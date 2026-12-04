package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// clearConfig moves into a fresh directory with every config source empty.
func clearConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv(config.EnvPath, "")
	t.Setenv(config.TokenEnv("unit"), "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg"))
	t.Setenv("HOME", filepath.Join(dir, "home"))
	return dir
}

// fakeWiki answers every page read with one page.
func fakeWiki(t *testing.T) string {
	t.Helper()
	page := pageFixture("1", "Runbook", storageBody)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, page)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// seedProject writes .jconf/config.toml in the current directory.
func seedProject(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(config.ProjectDir, config.ProjectFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

// TestProjectConfigIsDiscovered covers FR-001/FR-002: no flag, no env var.
func TestProjectConfigIsDiscovered(t *testing.T) {
	clearConfig(t)
	url := fakeWiki(t)
	seedProject(t, "default = \"unit\"\n\n[targets.unit]\nurl = "+quote(url)+"\ntoken = \"file-token\"\n")
	code, _, stderr := run(t, "page", "get", "1")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if strings.Contains(stderr, "wrote") {
		t.Fatalf("stderr = %q, want nothing written on an existing config", stderr)
	}
}

// TestDiscoveryIsPerDirectory covers FR-002: the config is cwd-relative.
func TestDiscoveryIsPerDirectory(t *testing.T) {
	dir := clearConfig(t)
	url := fakeWiki(t)
	seedProject(t, "default = \"unit\"\n\n[targets.unit]\nurl = "+quote(url)+"\ntoken = \"file-token\"\n")
	other := filepath.Join(dir, "nested")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	t.Chdir(other)
	code, _, stderr := run(t, "page", "get", "1")
	if code != int(errs.Config) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Config, stderr)
	}
	wantContains(t, "stderr", stderr, "no config at")
}

// TestExplicitPathBeatsDiscovery covers FR-001: the flag outranks the project file.
func TestExplicitPathBeatsDiscovery(t *testing.T) {
	clearConfig(t)
	seedProject(t, "default = \"unit\"\n\n[targets.unit]\nurl = \"https://wiki.example.com\"\ntoken = \"t\"\n")
	missing := filepath.Join(t.TempDir(), "absent.toml")
	code, _, stderr := run(t, "page", "get", "1", "--config", missing)
	if code != int(errs.Config) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Config, stderr)
	}
	wantContains(t, "stderr", stderr, missing)
}

// TestEmptyConfigFlagIsUsage covers the `--config=` edge case.
func TestEmptyConfigFlagIsUsage(t *testing.T) {
	clearConfig(t)
	code, _, stderr := run(t, "page", "get", "1", "--config=")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	wantContains(t, "stderr", stderr, "--config")
}

// TestMissingConfigNamesConfigInit covers FR-015: a command that needs a config
// fails with the diagnostic plus the one command that creates it, and never asks.
func TestMissingConfigNamesConfigInit(t *testing.T) {
	dir := clearConfig(t)
	w := scriptSetup(t, answer{text: fakeWiki(t)}, answer{text: "s3cr3t", hidden: true})

	code, stdout, stderr := run(t, "page", "get", "1")
	if code != int(errs.Config) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Config, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty on a failure", stdout)
	}
	wantContains(t, "stderr", stderr, "no config at", "jconf config init")
	if w.calls != 0 {
		t.Fatalf("the wizard ran %d times, want none", w.calls)
	}
	if _, err := os.Stat(filepath.Join(dir, config.ProjectDir)); !os.IsNotExist(err) {
		t.Fatalf("%s created without a request: %v", config.ProjectDir, err)
	}
}

// TestDiscoveredConfigRefusesEnvToken covers FR-015.
func TestDiscoveredConfigRefusesEnvToken(t *testing.T) {
	clearConfig(t)
	seedProject(t, "default = \"unit\"\n\n[targets.unit]\nurl = \"https://wiki.example.com\"\n")
	t.Setenv("JCONF_UNIT_TOKEN", "s3cr3t")
	code, _, stderr := run(t, "page", "get", "1")
	if code != int(errs.Config) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Config, stderr)
	}
	wantContains(t, "stderr", stderr, "takes its token from the environment", config.EnvPath)
}

// TestExistingConfigIsNotEdited covers FR-007: a missing token is an error, not a prompt.
func TestExistingConfigIsNotEdited(t *testing.T) {
	clearConfig(t)
	body := "default = \"unit\"\n\n[targets.unit]\nurl = \"https://wiki.example.com\"\n"
	path := seedProject(t, body)
	w := scriptSetup(t, answer{text: "https://wiki.example.com"}, answer{text: "s3cr3t", hidden: true})
	code, _, stderr := run(t, "page", "get", "1")
	if code != int(errs.Config) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Config, stderr)
	}
	wantContains(t, "stderr", stderr, "has no token")
	if w.calls != 0 {
		t.Fatalf("the wizard ran %d times for an existing config", w.calls)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(after) != body {
		t.Fatalf("config changed to %q", after)
	}
}

// TestCompletionNeverPrompts covers FR-012.
func TestCompletionNeverPrompts(t *testing.T) {
	dir := clearConfig(t)
	w := scriptSetup(t)
	code, _, stderr := run(t, "__complete", "--target", "")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if w.calls != 0 {
		t.Fatalf("completion ran the wizard %d times", w.calls)
	}
	if _, err := os.Stat(filepath.Join(dir, config.ProjectDir)); !os.IsNotExist(err) {
		t.Fatalf("completion created %s: %v", config.ProjectDir, err)
	}
}

// TestCompletionListsDiscoveredTargets covers the read-only completion path.
func TestCompletionListsDiscoveredTargets(t *testing.T) {
	clearConfig(t)
	seedProject(t, "default = \"unit\"\n\n[targets.unit]\nurl = \"https://wiki.example.com\"\ntoken = \"t\"\n")
	code, stdout, stderr := run(t, "__complete", "--target", "")
	if code != int(errs.OK) {
		t.Fatalf("code = %d (%q)", code, stderr)
	}
	wantContains(t, "stdout", stdout, "unit")
}

// TestVersionTouchesNothing covers FR-012 for --version.
func TestVersionTouchesNothing(t *testing.T) {
	dir := clearConfig(t)
	code, _, stderr := run(t, "--version")
	if code != int(errs.OK) {
		t.Fatalf("code = %d (%q)", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, config.ProjectDir)); !os.IsNotExist(err) {
		t.Fatalf("--version created %s: %v", config.ProjectDir, err)
	}
}

// quote renders a TOML basic string for the fixtures above.
func quote(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `\"`) + `"`
}
