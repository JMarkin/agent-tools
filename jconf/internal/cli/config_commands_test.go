package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

// userConfig points the run at a temporary XDG home and an empty project
// directory, then returns the user-level file the shared commands write.
func userConfig(t *testing.T) string {
	t.Helper()
	t.Chdir(t.TempDir())
	home := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv(config.EnvPath, "")
	return filepath.Join(home, "jconf", "config.toml")
}

// writeConfigFile stores body at path, creating the parent directory.
func writeConfigFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// readConfigDoc reads the file as a document, so a test asserts what a write kept.
func readConfigDoc(t *testing.T, path string) map[string]any {
	t.Helper()
	doc, err := libconfig.ReadDocument(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return doc
}

func TestConfigImportOverrides(t *testing.T) {
	path := userConfig(t)
	writeConfigFile(t, path, "import=['targets.toml']\ndefault='work'")
	writeConfigFile(t, filepath.Join(filepath.Dir(path), "targets.toml"), "[targets.work]\nurl='https://wiki.example.com'\ntoken='canary'\ntimeout='8s'")
	for _, args := range [][]string{{"set", "targets.work.timeout=3s"}, {"unset", "targets.work.timeout"}} {
		if code, _, stderr := run(t, append([]string{"config"}, args...)...); code != 0 {
			t.Fatal(stderr)
		}
	}
	cfg, err := config.Load(path)
	if err != nil || cfg.Targets["work"].Timeout != "8s" {
		t.Fatalf("import fallback: %v", err)
	}
	code, out, stderr := run(t, "config", "show")
	if code != 0 || !strings.Contains(out, "targets.work.token = <masked>") || strings.Contains(out+stderr, "canary") {
		t.Fatal("imported token not masked")
	}
	raw, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(raw), "canary") || strings.Contains(string(raw), "wiki.example.com") {
		t.Fatal("import copied to main file")
	}
}

// TestConfigShowPrintsPathFileValuesAndDefaults covers US1: the payload names the
// path, every effective setting and where each value came from.
func TestConfigShowPrintsPathFileValuesAndDefaults(t *testing.T) {
	path := userConfig(t)
	writeConfigFile(t, path, "default = \"work\"\nhandwritten = \"keep\"\n\n"+
		"[targets.work]\nurl = \"https://wiki.example.com\"\n")

	code, stdout, stderr := run(t, "config")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	for _, want := range []string{
		"path = " + path + "\n",
		`default = "work" # file`,
		`handwritten = "keep" # file`,
		`targets.work.url = "https://wiki.example.com" # file`,
		`targets.work.timeout = "30s" # default`,
		`targets.work.max_download = 52428800 # default`,
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout = %q, want it to contain %q", stdout, want)
		}
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

// TestConfigShowMasksTheTokenAtEveryOrigin covers FR-003: no prefix or suffix of
// a credential survives, whatever source it came from.
func TestConfigShowMasksTheTokenAtEveryOrigin(t *testing.T) {
	const token = "shaped-token-7c1e"
	path := userConfig(t)
	writeConfigFile(t, path, "default = \"work\"\n\n[targets.work]\n"+
		"url = \"https://wiki.example.com\"\ntoken = \""+token+"\"\n")
	t.Setenv(config.TokenEnv("work"), "")

	cases := []struct {
		name   string
		args   []string
		env    string
		origin string
	}{
		{name: "file", args: []string{"config"}, origin: "file"},
		{name: "environment", args: []string{"config"}, env: token + "-env", origin: "env"},
		{name: "flag", args: []string{"config", "--token", token + "-flag"}, env: token + "-env", origin: "flag"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(config.TokenEnv("work"), tc.env)
			code, stdout, stderr := run(t, tc.args...)
			if code != int(errs.OK) {
				t.Fatalf("code = %d (%q)", code, stderr)
			}
			want := "targets.work.token = <masked> # " + tc.origin
			if !strings.Contains(stdout, want) {
				t.Errorf("stdout = %q, want it to contain %q", stdout, want)
			}
			if strings.Contains(stdout+stderr, token) {
				t.Errorf("credential leaked into the output: %q", stdout+stderr)
			}
		})
	}
}

// TestConfigShowReportsTheTimeoutFlag covers the second override jconf applies: a
// --timeout replaces the target's own value and its default, never beside it.
func TestConfigShowReportsTheTimeoutFlag(t *testing.T) {
	path := userConfig(t)
	writeConfigFile(t, path, "default = \"work\"\n\n[targets.work]\nurl = \"https://wiki.example.com\"\n")

	code, stdout, stderr := run(t, "config", "--timeout", "5s")
	if code != int(errs.OK) {
		t.Fatalf("code = %d (%q)", code, stderr)
	}
	if !strings.Contains(stdout, `targets.work.timeout = "5s" # flag`) {
		t.Errorf("stdout = %q, want the flag value", stdout)
	}
	if strings.Contains(stdout, `targets.work.timeout = "30s"`) {
		t.Errorf("stdout = %q, want the default replaced, not repeated", stdout)
	}
}

// TestConfigPathPrintsOnlyThePath covers FR-004 and the two scope destinations.
func TestConfigPathPrintsOnlyThePath(t *testing.T) {
	user := userConfig(t)
	cases := map[string]struct {
		args []string
		want string
	}{
		"default": {args: []string{"config", "path"}, want: user},
		"global":  {args: []string{"config", "path", "--global"}, want: user},
		"local":   {args: []string{"config", "path", "--local"}, want: filepath.Join(".jconf", "config.toml")},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			code, stdout, stderr := run(t, tc.args...)
			if code != int(errs.OK) {
				t.Fatalf("code = %d (%q)", code, stderr)
			}
			if stdout != tc.want+"\n" {
				t.Errorf("stdout = %q, want %q", stdout, tc.want+"\n")
			}
			if stderr != "" {
				t.Errorf("stderr = %q, want empty", stderr)
			}
		})
	}
}

// TestConfigSetKeepsUnknownKeysAndUnsetRemovesOne covers FR-005 and FR-006: a
// write preserves what it does not know, and unset touches one leaf.
func TestConfigSetKeepsUnknownKeysAndUnsetRemovesOne(t *testing.T) {
	path := userConfig(t)
	writeConfigFile(t, path, "handwritten = \"keep\"\n")

	code, stdout, stderr := run(t, "config", "set",
		"targets.dev.url=https://dev.example.com", "targets.dev.timeout=10s")
	if code != int(errs.OK) {
		t.Fatalf("set code = %d (%q)", code, stderr)
	}
	if stdout != "" || stderr != "" {
		t.Errorf("set printed stdout %q stderr %q, want nothing", stdout, stderr)
	}
	doc := readConfigDoc(t, path)
	if doc["handwritten"] != "keep" {
		t.Errorf("unknown key = %v, want it kept", doc["handwritten"])
	}
	targets, _ := doc["targets"].(map[string]any)
	dev, _ := targets["dev"].(map[string]any)
	if dev["url"] != "https://dev.example.com" || dev["timeout"] != "10s" {
		t.Fatalf("targets.dev = %v, want the two written values", dev)
	}

	if code, _, stderr = run(t, "config", "unset", "targets.dev.timeout"); code != int(errs.OK) {
		t.Fatalf("unset code = %d (%q)", code, stderr)
	}
	doc = readConfigDoc(t, path)
	targets, _ = doc["targets"].(map[string]any)
	dev, _ = targets["dev"].(map[string]any)
	if _, kept := dev["timeout"]; kept {
		t.Error("targets.dev.timeout survived unset")
	}
	if dev["url"] != "https://dev.example.com" {
		t.Errorf("targets.dev.url = %v, want the sibling kept", dev["url"])
	}

	code, _, stderr = run(t, "config", "unset", "targets.dev.timeout")
	if code != int(errs.OK) {
		t.Fatalf("absent unset code = %d, want %d", code, errs.OK)
	}
	if !strings.Contains(stderr, "targets.dev.timeout is not set") {
		t.Errorf("stderr = %q, want the absent-key notice", stderr)
	}
}

// TestConfigSetHonoursScopeFlags covers FR-008 at the file level: --local writes
// the project file, --global the user file, and both together write nothing.
func TestConfigSetHonoursScopeFlags(t *testing.T) {
	user := userConfig(t)
	local := filepath.Join(".jconf", "config.toml")

	if code, _, stderr := run(t, "config", "set", "--local", "default=dev"); code != int(errs.OK) {
		t.Fatalf("local code = %d (%q)", code, stderr)
	}
	if got := readConfigDoc(t, local)["default"]; got != "dev" {
		t.Errorf("local default = %v, want dev", got)
	}
	if _, err := os.Stat(user); err == nil {
		t.Error("--local wrote the user-level file too")
	}

	if code, _, stderr := run(t, "config", "set", "--global", "default=prod"); code != int(errs.OK) {
		t.Fatalf("global code = %d (%q)", code, stderr)
	}
	if got := readConfigDoc(t, user)["default"]; got != "prod" {
		t.Errorf("global default = %v, want prod", got)
	}
	if got := readConfigDoc(t, local)["default"]; got != "dev" {
		t.Errorf("global write changed the local file: default = %v", got)
	}

	code, stdout, stderr := run(t, "config", "set", "--global", "--local", "default=both")
	if code != int(errs.Usage) {
		t.Fatalf("conflict code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	if stdout != "" || !strings.Contains(stderr, "--global and --local cannot be combined") {
		t.Errorf("conflict stdout %q stderr %q, want one usage line", stdout, stderr)
	}
}

// TestConfigSetFollowsTheExplicitPath covers the jconf half of the adapter: the
// existing --config flag and $JCONF_CONFIG pick the file, and a scope conflicts.
func TestConfigSetFollowsTheExplicitPath(t *testing.T) {
	userConfig(t)
	explicit := filepath.Join(t.TempDir(), "custom.toml")
	t.Setenv(config.EnvPath, explicit)

	if code, _, stderr := run(t, "config", "set", "default=dev"); code != int(errs.OK) {
		t.Fatalf("code = %d (%q)", code, stderr)
	}
	if got := readConfigDoc(t, explicit)["default"]; got != "dev" {
		t.Errorf("explicit default = %v, want dev", got)
	}

	code, _, stderr := run(t, "config", "set", "--local", "default=dev")
	if code != int(errs.Usage) {
		t.Fatalf("scope code = %d, want %d (%q)", code, errs.Usage, stderr)
	}
	if !strings.Contains(stderr, config.EnvPath) {
		t.Errorf("stderr = %q, want it to name %s", stderr, config.EnvPath)
	}
}

func TestCredentialInventoryRejectsMalformedReference(t *testing.T) {
	path := userConfig(t)
	writeConfigFile(t, path, "[targets.work]\nurl = 'https://wiki.example.com'\ntoken = '{{nope:private-value}}'\n")
	creds, err := targetCredentials(libconfig.Location{Path: path, Trusted: true})
	if err == nil || !strings.Contains(err.Error(), "targets.work.token") || strings.Contains(err.Error(), "private-value") || len(creds) != 0 {
		t.Fatalf("credentials = %+v, err = %v", creds, err)
	}
}
