package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// settingsFixture writes a settings file and returns its path.
func settingsFixture(t *testing.T, dir, body string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(dir, settingsDir, settingsFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSettingsDiscoveryWalksUp(t *testing.T) {
	root := t.TempDir()
	instances := "[[confluence.instances]]\nurl = \"https://wiki.example.com\"\ntoken = \"secret\"\n"
	path := settingsFixture(t, root, instances, 0o600)
	deep := filepath.Join(root, "project", "sub")
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := Default()
	got := LoadSettings(&cfg, deep)
	if got.Path != path {
		t.Fatalf("path = %q, want %q", got.Path, path)
	}
	if got.Refusal != "" {
		t.Fatalf("refusal = %q, want none", got.Refusal)
	}
	if len(got.Instances) != 1 || got.Instances[0].URL != "https://wiki.example.com" {
		t.Fatalf("instances = %+v", got.Instances)
	}
}

func TestSettingsFirstFileWins(t *testing.T) {
	root := t.TempDir()
	settingsFixture(t, root, "format = \"json\"\n", 0o600)
	inner := filepath.Join(root, "project")
	innerPath := settingsFixture(t, inner, "max_tokens = 100\n", 0o600)
	cfg := Default()
	got := LoadSettings(&cfg, filepath.Join(inner, "sub"))
	if got.Path != innerPath {
		t.Fatalf("path = %q, want the nearest file %q", got.Path, innerPath)
	}
	if cfg.MaxTokens != 100 {
		t.Fatalf("max_tokens = %d, want 100", cfg.MaxTokens)
	}
	if cfg.Format != "md" {
		t.Fatalf("format = %q, want the unchanged default: only the first file counts", cfg.Format)
	}
}

func TestSettingsRefusalChangesNothing(t *testing.T) {
	cases := []struct {
		name string
		mode os.FileMode
		want string
	}{
		{"group readable", 0o640, "mode 0640"},
		{"other readable", 0o604, "mode 0604"},
		{"group writable", 0o620, "mode 0620"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			body := "format = \"json\"\n[[confluence.instances]]\nurl = \"https://wiki.example.com\"\ntoken = \"secret\"\n"
			path := settingsFixture(t, root, body, tc.mode)
			cfg := Default()
			got := LoadSettings(&cfg, root)
			if got.Refusal == "" {
				t.Fatal("an open settings file was accepted")
			}
			if !strings.Contains(got.Refusal, path) || !strings.Contains(got.Refusal, tc.want) {
				t.Fatalf("refusal = %q, want the path and %q", got.Refusal, tc.want)
			}
			if cfg.Format != "md" {
				t.Fatalf("format = %q, want the refused value unused", cfg.Format)
			}
			if len(got.Instances) != 0 {
				t.Fatalf("instances = %+v, want none from a refused file", got.Instances)
			}
		})
	}
}

func TestTrustRefusalNamesTheWrongProperty(t *testing.T) {
	if got := trustRefusal("/w/.jget/settings.toml", 0o600, 1000, 1000); got != "" {
		t.Fatalf("refusal = %q, want none for an owner-only file", got)
	}
	if got := trustRefusal("/w/.jget/settings.toml", 0o400, 1000, 1000); got != "" {
		t.Fatalf("refusal = %q, want none for a stricter mode", got)
	}
	foreign := trustRefusal("/w/.jget/settings.toml", 0o600, 1001, 1000)
	if !strings.Contains(foreign, "not by you") {
		t.Fatalf("refusal = %q, want the ownership reason", foreign)
	}
	open := trustRefusal("/w/.jget/settings.toml", 0o644, 1000, 1000)
	if !strings.Contains(open, "chmod 600") {
		t.Fatalf("refusal = %q, want the mode reason", open)
	}
}

func TestSettingsOverlayBeatsTheUserConfig(t *testing.T) {
	root := t.TempDir()
	settingsFixture(t, root, "format = \"json\"\nmax_tokens = 100\n", 0o600)
	cfg := Default()
	cfg.MaxTokens = 7
	cfg.Timeout = Duration{5 * time.Second}
	got := LoadSettings(&cfg, root)
	if got.Refusal != "" {
		t.Fatalf("refusal = %q, want none", got.Refusal)
	}
	if cfg.Format != "json" || cfg.MaxTokens != 100 {
		t.Fatalf("project keys not applied: format %q, max_tokens %d", cfg.Format, cfg.MaxTokens)
	}
	if cfg.Timeout.Duration != 5*time.Second {
		t.Fatalf("timeout = %s, want the value the project file does not name", cfg.Timeout.Duration)
	}
}

func TestSettingsKeepsProjectInstancesApart(t *testing.T) {
	root := t.TempDir()
	body := "[[confluence.instances]]\nurl = \"https://project.example\"\ntoken = \"project-token\"\n"
	settingsFixture(t, root, body, 0o600)
	cfg := Default()
	cfg.Confluence.Instances = []InstanceEntry{{URL: "https://user.example", Token: "user-token"}}
	got := LoadSettings(&cfg, root)
	if len(got.Instances) != 1 || got.Instances[0].URL != "https://project.example" {
		t.Fatalf("project instances = %+v", got.Instances)
	}
	if len(cfg.Confluence.Instances) != 1 || cfg.Confluence.Instances[0].URL != "https://user.example" {
		t.Fatalf("user instances = %+v, want the user entry untouched", cfg.Confluence.Instances)
	}
}

func TestSettingsBrokenTomlIsRefused(t *testing.T) {
	root := t.TempDir()
	path := settingsFixture(t, root, "format = [\n", 0o600)
	cfg := Default()
	got := LoadSettings(&cfg, root)
	if !strings.Contains(got.Refusal, path) {
		t.Fatalf("refusal = %q, want the path", got.Refusal)
	}
	if len(got.Instances) != 0 || cfg.Format != "md" {
		t.Fatalf("a broken file changed the configuration: %+v", cfg)
	}
}

func TestRefusedSettingsWarnOnceOnStderr(t *testing.T) {
	root := t.TempDir()
	path := settingsFixture(t, root, "format = \"json\"\n", 0o644)
	inTempHome(t)
	t.Chdir(root)
	var out, errOut bytes.Buffer
	a := newApp(&out, &errOut, strings.NewReader(""))
	if a.cfg.Format != "md" {
		t.Fatalf("format = %q, want the refused value unused", a.cfg.Format)
	}
	if got := strings.Count(errOut.String(), path); got != 1 {
		t.Fatalf("stderr = %q, want one warning naming %s", errOut.String(), path)
	}
}

// TestOpenSettingsFileIsRefusedAndUnused covers FR-026 and SC-010 at the command
// level: the run warns once about the path and the wrong permission and sends no
// credential from the file.
func TestOpenSettingsFileIsRefusedAndUnused(t *testing.T) {
	home := inTempHome(t)
	srv, seen := fixture(t, pageHTML, "text/html")
	project := filepath.Join(home, "project")
	path := settingsFixture(t, project,
		"[[confluence.instances]]\nurl = \""+srv.URL+"\"\ntoken = \"refused-token\"\n", 0o644)
	t.Chdir(project)

	code, _, errOut := runAgain(t, "fetch", srv.URL+"/pages/1/Runbook")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if got := seen.Get("Authorization"); got != "" {
		t.Fatalf("a refused file supplied a credential: Authorization = %q", got)
	}
	if got := strings.Count(errOut, path); got != 1 {
		t.Fatalf("stderr = %q, want one warning naming %s", errOut, path)
	}
	if !strings.Contains(errOut, "0644") || !strings.Contains(errOut, "chmod 600") {
		t.Fatalf("stderr = %q, want the wrong permission", errOut)
	}
	if strings.Contains(errOut, "refused-token") {
		t.Fatalf("the warning names the secret: %q", errOut)
	}
}

// TestProjectKeyYieldsToTheFlag covers FR-025: the project file sets an ordinary
// jget key, and a command-line flag still wins over it.
func TestProjectKeyYieldsToTheFlag(t *testing.T) {
	home := inTempHome(t)
	srv, _ := fixture(t, pageHTML, "text/html")
	project := filepath.Join(home, "project")
	settingsFixture(t, project, "format = \"json\"\n", 0o600)
	t.Chdir(project)

	code, out, errOut := runAgain(t, "fetch", srv.URL)
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.HasPrefix(out, "{") || !strings.Contains(out, `"schema"`) {
		t.Fatalf("the project format did not apply:\n%s", out)
	}
	code, out, errOut = runAgain(t, "fetch", srv.URL, "--format", "md")
	if code != int(errs.OK) {
		t.Fatalf("flagged exit = %d, stderr = %s", code, errOut)
	}
	if !strings.HasPrefix(out, "# Garden tools") {
		t.Fatalf("the flag lost to the project file:\n%s", out)
	}
}
