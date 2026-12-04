package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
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

// fakeTerminal makes the CLI believe it owns a terminal and reports how often
// the prompt path was entered.
func fakeTerminal(t *testing.T, lines, secrets []string) *int {
	t.Helper()
	calls := 0
	prevPromptable, prevOpen := libconfig.Promptable, libconfig.OpenConsole
	libconfig.Promptable = func() bool { return true }
	libconfig.OpenConsole = func(io.Writer) (*libconfig.Console, error) {
		calls++
		return fakeConsole(lines, secrets).Console, nil
	}
	t.Cleanup(func() { libconfig.Promptable, libconfig.OpenConsole = prevPromptable, prevOpen })
	return &calls
}

// noTerminal removes the controlling terminal, as CI and cron have none.
func noTerminal(t *testing.T) {
	t.Helper()
	prev := libconfig.Promptable
	libconfig.Promptable = func() bool { return false }
	t.Cleanup(func() { libconfig.Promptable = prev })
}

// pageServer answers every page read with one page.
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
	noTerminal(t)
	url := fakeWiki(t)
	seedProject(t, "default = \"unit\"\n\n[targets.unit]\nurl = "+quote(url)+"\ntoken = \"file-token\"\n")
	code, _, stderr := run(t, "page", "get", "1")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if strings.Contains(stderr, "wrote") {
		t.Fatalf("stderr = %q, want no setup on an existing config", stderr)
	}
}

// TestDiscoveryIsPerDirectory covers FR-002: the config is cwd-relative.
func TestDiscoveryIsPerDirectory(t *testing.T) {
	dir := clearConfig(t)
	noTerminal(t)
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
	noTerminal(t)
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

// TestBootstrapWritesConfig covers FR-004..FR-006, FR-010: one first run, one notice.
func TestBootstrapWritesConfig(t *testing.T) {
	// A temp dir is no work tree, and an unknown git state refuses a secret; the
	// wizard itself goes away in T033.
	prevIgnore := libconfig.IgnoreState
	libconfig.IgnoreState = func(_, _ string) libconfig.GitState { return libconfig.GitState{} }
	t.Cleanup(func() { libconfig.IgnoreState = prevIgnore })

	dir := clearConfig(t)
	calls := fakeTerminal(t, []string{fakeWiki(t), ""}, []string{"s3cr3t"})
	code, stdout, stderr := run(t, "page", "get", "1")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if *calls != 1 {
		t.Fatalf("prompted %d times, want 1", *calls)
	}
	assertWrittenConfig(t, filepath.Join(dir, config.ProjectDir, config.ProjectFile))
	for what, text := range map[string]string{"stdout": stdout, "stderr": stderr} {
		if strings.Contains(text, "s3cr3t") {
			t.Fatalf("%s leaked the token: %q", what, text)
		}
	}
	if strings.Count(stderr, "wrote ") != 1 {
		t.Fatalf("stderr = %q, want exactly one wrote line", stderr)
	}
	second, _, secondErr := run(t, "page", "get", "1")
	if second != int(errs.OK) {
		t.Fatalf("second run code = %d (%q)", second, secondErr)
	}
	if strings.Contains(secondErr, "wrote") || strings.Contains(secondErr, "No config found") {
		t.Fatalf("second run asked again: %q", secondErr)
	}
}

// assertWrittenConfig checks the file the setup produced: private, and usable.
func assertWrittenConfig(t *testing.T, path string) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read written config: %v", err)
	}
	if !strings.Contains(string(body), "default = ") || !strings.Contains(string(body), "url = ") {
		t.Fatalf("written config is incomplete: %q", body)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("file mode = %o, want 600", mode)
	}
	dir, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatalf("stat dir: %v", err)
	}
	if mode := dir.Mode().Perm(); mode != 0o700 {
		t.Fatalf("dir mode = %o, want 700", mode)
	}
	ignore, err := os.ReadFile(filepath.Join(filepath.Dir(path), ".gitignore"))
	if err != nil {
		t.Fatalf("read .gitignore: %v", err)
	}
	if !strings.Contains(string(ignore), config.ProjectFile) {
		t.Fatalf(".gitignore does not ignore the config: %q", ignore)
	}
}

// TestBootstrapCancelled covers FR-011: an abandoned prompt writes nothing.
func TestBootstrapCancelled(t *testing.T) {
	dir := clearConfig(t)
	fakeTerminal(t, []string{""}, nil)
	code, _, stderr := run(t, "page", "get", "1")
	if code != int(errs.Usage) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	wantContains(t, "stderr", stderr, "setup canceled")
	if _, err := os.Stat(filepath.Join(dir, config.ProjectDir)); !os.IsNotExist(err) {
		t.Fatalf(".jconf exists after a canceled setup: %v", err)
	}
}

// TestNoPromptWithoutTerminal covers FR-008 and SC-002: fast, silent, no files.
func TestNoPromptWithoutTerminal(t *testing.T) {
	dir := clearConfig(t)
	calls := fakeTerminal(t, nil, nil)
	noTerminal(t) // last stub wins: no terminal available at all
	start := time.Now()
	code, _, stderr := run(t, "page", "get", "1")
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("non-interactive failure took %v, want under a second", elapsed)
	}
	if code != int(errs.Config) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Config, stderr)
	}
	wantContains(t, "stderr", stderr, "no config at", config.EnvPath)
	if *calls != 0 {
		t.Fatalf("prompted %d times without a terminal", *calls)
	}
	if _, err := os.Stat(filepath.Join(dir, config.ProjectDir)); !os.IsNotExist(err) {
		t.Fatalf(".jconf created without a terminal: %v", err)
	}
}

// TestDiscoveredConfigRefusesEnvToken covers FR-015.
func TestDiscoveredConfigRefusesEnvToken(t *testing.T) {
	clearConfig(t)
	noTerminal(t)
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
	calls := fakeTerminal(t, []string{"https://wiki.example.com"}, []string{"s3cr3t"})
	code, _, stderr := run(t, "page", "get", "1")
	if code != int(errs.Config) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.Config, stderr)
	}
	wantContains(t, "stderr", stderr, "has no token")
	if *calls != 0 {
		t.Fatalf("prompted %d times for an existing config", *calls)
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
	calls := fakeTerminal(t, nil, nil)
	code, _, stderr := run(t, "__complete", "--target", "")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if *calls != 0 {
		t.Fatalf("completion prompted %d times", *calls)
	}
	if _, err := os.Stat(filepath.Join(dir, config.ProjectDir)); !os.IsNotExist(err) {
		t.Fatalf("completion created .jconf: %v", err)
	}
}

// TestCompletionListsDiscoveredTargets covers the read-only completion path.
func TestCompletionListsDiscoveredTargets(t *testing.T) {
	clearConfig(t)
	noTerminal(t)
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
		t.Fatalf("--version created .jconf: %v", err)
	}
}

// quote renders a TOML basic string for the fixtures above.
func quote(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `\"`) + `"`
}
