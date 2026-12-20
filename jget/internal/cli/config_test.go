package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pelletier/go-toml/v2"
	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/upgrade"
)

func TestUpgradeSkipsConfig(t *testing.T) {
	if upgrade.Disabled() {
		t.Skip("upgrade disabled in this build")
	}
	t.Setenv("JGET_CONFIG", filepath.Join(inTempHome(t), "missing.toml"))
	a := defaultApp(&bytes.Buffer{}, &bytes.Buffer{}, nil)
	args := []string{"--config", "missing.toml", "upgrade"}
	root := a.rootForArgs(args)
	cmd, _, err := root.Find(args)
	if err != nil || cmd.Name() != "upgrade" {
		t.Fatalf("find upgrade: %v, %v", cmd, err)
	}
	if a.configErr != nil {
		t.Fatalf("loaded config before upgrade: %v", a.configErr)
	}
	cmd.RunE = func(*cobra.Command, []string) error { return nil }
	root.SetArgs(args)
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
}

func TestPrintConfigRejectsUpgrade(t *testing.T) {
	if upgrade.Disabled() {
		t.Skip("upgrade disabled in this build")
	}
	var out, stderr bytes.Buffer
	if code := Main([]string{"--print-config", "upgrade"}, &out, &stderr); code != int(errs.Usage) || !strings.Contains(stderr.String(), "--print-config") {
		t.Fatalf("exit = %d, stderr = %s", code, &stderr)
	}
}

func TestOfflineSkipsUpgradeNotice(t *testing.T) {
	path := filepath.Join(inTempHome(t), "offline.toml")
	workDir(t)
	t.Setenv(Tool.Env, "")
	if err := os.WriteFile(path, []byte("offline = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := notifyUpgrade
	t.Cleanup(func() { notifyUpgrade = old })
	notifyUpgrade = func(*cobra.Command) { t.Fatal("unexpected upgrade check") }
	for _, args := range [][]string{{"--offline", "version"}, {"--config", path, "version"}, {"--print-config"}} {
		var out, stderr bytes.Buffer
		if code := Main(args, &out, &stderr); code != int(errs.OK) {
			t.Fatalf("%v: exit = %d, stderr = %s", args, code, &stderr)
		}
	}
}

// inTempHome points every XDG directory at a fresh temp tree.
func inTempHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("JGET_MAX_STALE", "")
	if err := os.Unsetenv("JGET_MAX_STALE"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	// The loopback fixtures the CLI tests serve are otherwise blocked.
	t.Setenv("JGET_SSRF_ALLOWLIST", "127.0.0.1/32")
	return dir
}

// workDir points the run at an empty working directory under the temp home, so
// no project settings file can be discovered by accident.
func workDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "work")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	return dir
}

// settingsFile writes max_tokens = tokens at path and returns the path.
func settingsFile(t *testing.T, path string, tokens int) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(fmt.Sprintf("max_tokens = %d\n", tokens)), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// printConfig runs --print-config and returns the configuration.
func printConfig(t *testing.T, args ...string) Config {
	t.Helper()
	var out, errOut bytes.Buffer
	if code := Main(append([]string{"--print-config"}, args...), &out, &errOut); code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut.String())
	}
	var c Config
	if err := toml.Unmarshal(out.Bytes(), &c); err != nil {
		t.Fatalf("print-config is not TOML: %v\n%s", err, out.String())
	}
	return c
}

func TestConfigSearchOrder(t *testing.T) {
	house := inTempHome(t)
	work := workDir(t)
	t.Setenv(Tool.Env, "")
	named := settingsFile(t, filepath.Join(house, "named.toml"), 5)
	envPath := settingsFile(t, filepath.Join(house, "env.toml"), 4)
	project := settingsFile(t, filepath.Join(work, Tool.Project, Tool.File), 3)
	xdg := settingsFile(t, filepath.Join(house, "config", Tool.Dir, Tool.File), 2)
	home := settingsFile(t, filepath.Join(house, ".config", Tool.Dir, Tool.File), 1)

	if c := printConfig(t, "--config", named); c.MaxTokens != 5 {
		t.Fatalf("max_tokens = %d, want 5 from --config", c.MaxTokens)
	}
	t.Setenv(Tool.Env, envPath)
	if c := printConfig(t, "--config", named); c.MaxTokens != 5 {
		t.Fatalf("max_tokens = %d, want 5: the flag beats %s", c.MaxTokens, Tool.Env)
	}
	if c := printConfig(t); c.MaxTokens != 4 {
		t.Fatalf("max_tokens = %d, want 4 from %s", c.MaxTokens, Tool.Env)
	}
	t.Setenv(Tool.Env, "")
	if c := printConfig(t); c.MaxTokens != 3 {
		t.Fatalf("max_tokens = %d, want 3 from %s", c.MaxTokens, project)
	}
	if err := os.Remove(project); err != nil {
		t.Fatal(err)
	}
	if c := printConfig(t); c.MaxTokens != 2 {
		t.Fatalf("max_tokens = %d, want 2 from %s", c.MaxTokens, xdg)
	}
	if err := os.Remove(xdg); err != nil {
		t.Fatal(err)
	}
	if c := printConfig(t); c.MaxTokens != 1 {
		t.Fatalf("max_tokens = %d, want 1 from %s", c.MaxTokens, home)
	}
}

func TestExplicitMissingConfigDoesNotFallThrough(t *testing.T) {
	house := inTempHome(t)
	workDir(t)
	t.Setenv(Tool.Env, "")
	settingsFile(t, filepath.Join(house, "config", Tool.Dir, Tool.File), 7)
	missing := filepath.Join(house, "absent", Tool.File)
	var out, errOut bytes.Buffer
	code := Main([]string{"--print-config", "--config", missing}, &out, &errOut)
	if code != int(errs.Config) {
		t.Fatalf("exit = %d, want the config code: an explicit path must not fall through", code)
	}
	if out.Len() != 0 {
		t.Fatalf("stdout = %q, want nothing printed", out.String())
	}
	if !strings.Contains(errOut.String(), "no config at "+missing) {
		t.Fatalf("stderr = %q, want it to name %s", errOut.String(), missing)
	}
}

func TestNoConfigIsNotAnError(t *testing.T) {
	house := inTempHome(t)
	workDir(t)
	t.Setenv(Tool.Env, "")
	var out, errOut bytes.Buffer
	if code := Main([]string{"version"}, &out, &errOut); code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut.String())
	}
	if errOut.Len() != 0 {
		t.Fatalf("stderr = %q, want nothing without a config", errOut.String())
	}
	c := configOrFail(t)
	if c.Format != Default().Format || c.MaxTokens != Default().MaxTokens {
		t.Fatalf("resolved config = %+v, want the defaults", c)
	}
	for _, dir := range []string{filepath.Join(house, "config", Tool.Dir), filepath.Join(house, ".config", Tool.Dir)} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("%s exists: a run must never create a config", dir)
		}
	}
}

func TestDefaultConfig(t *testing.T) {
	dir := inTempHome(t)
	c := Default()
	if want := filepath.Join(dir, "data", "jget", "archive"); c.ArchiveDir != want {
		t.Fatalf("ArchiveDir = %q, want %q", c.ArchiveDir, want)
	}
	if c.Format != "md" || c.Color != "auto" || c.Cookies != "auto" {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.MaxBodyBytes != 8<<20 {
		t.Fatalf("MaxBodyBytes = %d, want 8 MiB", c.MaxBodyBytes)
	}
	if c.Timeout.Duration != 30*time.Second {
		t.Fatalf("Timeout = %s, want 30s", c.Timeout)
	}
}

func TestConfigFileThenEnvThenFlag(t *testing.T) {
	dir := inTempHome(t)
	cfgPath := filepath.Join(dir, "config", "jget", "settings.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	body := "format = \"json\"\nmax_tokens = 100\ntimeout = \"5s\"\n"
	if err := os.WriteFile(cfgPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JGET_ARCHIVE_DIR", filepath.Join(dir, "archive"))
	c := configOrFail(t)
	if c.Format != "json" || c.MaxTokens != 100 {
		t.Fatalf("config file not applied: %+v", c)
	}
	if c.Timeout.Duration != 5*time.Second {
		t.Fatalf("Timeout = %s, want 5s", c.Timeout)
	}
	if c.ArchiveDir != filepath.Join(dir, "archive") {
		t.Fatalf("env did not beat the default: %q", c.ArchiveDir)
	}
	root := NewRoot(&bytes.Buffer{}, &bytes.Buffer{})
	root.SetArgs([]string{"--format=md", "--max-tokens", "200", "version"})
	if err := root.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if got := root.Flags().Lookup("format").Value.String(); got != "md" {
		t.Fatalf("flag did not apply: %q", got)
	}
}

func TestEnvironmentFlags(t *testing.T) {
	inTempHome(t)
	t.Setenv("JGET_ARCHIVE", "0")
	t.Setenv("JGET_ARCHIVE_RAW", "0")
	t.Setenv("JGET_GUARD_BYPASS", "1")
	t.Setenv("JGET_SSRF_ALLOWLIST", "10.0.0.0/8, 192.168.0.0/16 ,")
	c := configOrFail(t)
	if c.Archive || c.ArchiveRaw {
		t.Fatalf("JGET_ARCHIVE* not honored: %+v", c)
	}
	if !c.GuardBypass {
		t.Fatal("JGET_GUARD_BYPASS not honored")
	}
	if len(c.SSRFAllowlist) != 2 {
		t.Fatalf("SSRFAllowlist = %v, want two entries", c.SSRFAllowlist)
	}
}

func TestBrokenConfigWarnsOnTheDiagnosticStream(t *testing.T) {
	dir := inTempHome(t)
	cfgPath := filepath.Join(dir, "config", "jget", "settings.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("format = [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := Main([]string{"version"}, &out, &errOut); code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "config file ignored") {
		t.Fatalf("stderr = %q, want the config warning", errOut.String())
	}
}

func TestVerboseResolvesFileThenEnvThenFlag(t *testing.T) {
	dir := inTempHome(t)
	cfgPath := filepath.Join(dir, "config", "jget", "settings.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("verbose = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c := configOrFail(t); !c.Verbose {
		t.Fatalf("config file verbose = %t, want true", c.Verbose)
	}
	t.Setenv("JGET_VERBOSE", "0")
	if c := configOrFail(t); c.Verbose {
		t.Fatalf("JGET_VERBOSE=0 verbose = %t, want false", c.Verbose)
	}
	var out, errOut bytes.Buffer
	if code := Main([]string{"--print-config", "--verbose"}, &out, &errOut); code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "verbose = true") {
		t.Fatalf("--verbose lost against the environment:\n%s", out.String())
	}
}

func TestMaxStaleResolvesFromFileEnvAndFlag(t *testing.T) {
	dir := inTempHome(t)
	cfgPath := filepath.Join(dir, "config", "jget", "settings.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("max_stale = \"5m\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := configOrFail(t)
	if c.MaxStale.Duration != 5*time.Minute {
		t.Fatalf("config file max_stale = %s, want 5m", c.MaxStale)
	}
	t.Setenv("JGET_MAX_STALE", "1h")
	if c := configOrFail(t); c.MaxStale.Duration != time.Hour {
		t.Fatalf("JGET_MAX_STALE max_stale = %s, want 1h", c.MaxStale)
	}
	var out, errOut bytes.Buffer
	if code := Main([]string{"--print-config", "--max-stale", "90s"}, &out, &errOut); code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "max_stale = '1m30s'") {
		t.Fatalf("the flag lost against the environment:\n%s", out.String())
	}
}

func TestFirefoxProfileResolvesFromFileEnvAndFlag(t *testing.T) {
	dir := inTempHome(t)
	cfgPath := filepath.Join(dir, "config", "jget", "settings.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("firefox_profile = '/tmp/from-file'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c := configOrFail(t); c.FirefoxProfile != "/tmp/from-file" {
		t.Fatalf("config file firefox_profile = %q, want /tmp/from-file", c.FirefoxProfile)
	}
	t.Setenv("JGET_FIREFOX_PROFILE", "/tmp/from-env")
	if c := configOrFail(t); c.FirefoxProfile != "/tmp/from-env" {
		t.Fatalf("JGET_FIREFOX_PROFILE firefox_profile = %q, want /tmp/from-env", c.FirefoxProfile)
	}
	var out, errOut bytes.Buffer
	if code := Main([]string{"--print-config", "--firefox-profile", "/tmp/from-flag"}, &out, &errOut); code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "firefox_profile = '/tmp/from-flag'") {
		t.Fatalf("the flag lost against the environment:\n%s", out.String())
	}
}

func TestBadMaxStaleEnvironmentExitsTwo(t *testing.T) {
	inTempHome(t)
	t.Setenv("JGET_MAX_STALE", "soon")
	var out, errOut bytes.Buffer
	if code := Main([]string{"version"}, &out, &errOut); code != int(errs.Usage) {
		t.Fatalf("exit = %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), "bad duration") {
		t.Fatalf("stderr = %q, want the bad duration message", errOut.String())
	}
}

func TestValidateRejectsBadValues(t *testing.T) {
	cases := []struct {
		name string
		mut  func(*Config)
	}{
		{"format", func(c *Config) { c.Format = "xml" }},
		{"color", func(c *Config) { c.Color = "rainbow" }},
		{"guard action", func(c *Config) { c.GuardAction = "ignore" }},
		{"max tokens", func(c *Config) { c.MaxTokens = -1 }},
		{"max body bytes", func(c *Config) { c.MaxBodyBytes = 0 }},
		{"timeout", func(c *Config) { c.Timeout = Duration{} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := Default()
			tc.mut(&c)
			err := c.Validate()
			if err == nil {
				t.Fatal("Validate accepted a bad value")
			}
			if got := errs.CodeOf(err); got != errs.Usage {
				t.Fatalf("code = %d, want usage", got)
			}
		})
	}
}

func TestPrintConfigRedactsSecrets(t *testing.T) {
	inTempHome(t)
	t.Setenv("JGET_LOGIN_WORK_PASSWORD", "hunter2")
	var out, errOut bytes.Buffer
	code := Main([]string{"--print-config"}, &out, &errOut)
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut.String())
	}
	if strings.Contains(out.String(), "hunter2") {
		t.Fatal("print-config leaked a secret")
	}
	var parsed map[string]any
	if err := toml.Unmarshal(out.Bytes(), &parsed); err != nil {
		t.Fatalf("print-config is not TOML: %v\n%s", err, out.String())
	}
	if parsed["format"] != "md" {
		t.Fatalf("format = %v, want md", parsed["format"])
	}
}

func TestUsageErrorExitsTwo(t *testing.T) {
	inTempHome(t)
	var out, errOut bytes.Buffer
	code := Main([]string{"--format=xml", "version"}, &out, &errOut)
	if code != int(errs.Usage) {
		t.Fatalf("exit = %d, want 2", code)
	}
	if !strings.HasPrefix(errOut.String(), "jget: error: ") {
		t.Fatalf("stderr = %q, want the documented prefix", errOut.String())
	}
}

func TestFlagErrorPrintsOnce(t *testing.T) {
	inTempHome(t)
	var out, errOut bytes.Buffer
	if code := Main([]string{"--bogus"}, &out, &errOut); code != int(errs.Usage) {
		t.Fatalf("exit = %d, want 2", code)
	}
	if got := strings.Count(errOut.String(), "unknown flag: --bogus"); got != 1 {
		t.Fatalf("stderr = %q, want the flag error once", errOut.String())
	}
}

func TestHelpListsCommandsWithoutNetwork(t *testing.T) {
	inTempHome(t)
	var out, errOut bytes.Buffer
	if code := Main([]string{"--help"}, &out, &errOut); code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut.String())
	}
	for _, want := range []string{"version", "--print-config"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("help misses %q:\n%s", want, out.String())
		}
	}
}

func TestVersionCommand(t *testing.T) {
	inTempHome(t)
	var out, errOut bytes.Buffer
	if code := Main([]string{"version"}, &out, &errOut); code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut.String())
	}
	if got, want := out.String(), "jget "+version+"\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestKitesurfArtifactResolvesFromFileEnvAndFlag(t *testing.T) {
	inTempHome(t)
	if got := configOrFail(t).KitesurfArtifact; got != "" {
		t.Fatalf("default kitesurf_artifact = %q, want empty", got)
	}
	writeConfig(t, "kitesurf_artifact = '/tmp/from-file'\n")
	if got := configOrFail(t).KitesurfArtifact; got != "/tmp/from-file" {
		t.Fatalf("config file kitesurf_artifact = %q, want /tmp/from-file", got)
	}
	t.Setenv("JGET_KITESURF_ARTIFACT", "/tmp/from-env")
	if got := configOrFail(t).KitesurfArtifact; got != "/tmp/from-env" {
		t.Fatalf("JGET_KITESURF_ARTIFACT kitesurf_artifact = %q, want /tmp/from-env", got)
	}
	var out, errOut bytes.Buffer
	if code := Main([]string{"--print-config", "--kitesurf-artifact", "/tmp/from-flag"}, &out, &errOut); code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut.String())
	}
	if want := "kitesurf_artifact = '/tmp/from-flag'"; !strings.Contains(out.String(), want) {
		t.Fatalf("the flag lost against the environment:\n%s", out.String())
	}
}

func TestNoVMCookiesResolvesFromFileEnvAndFlag(t *testing.T) {
	inTempHome(t)
	if configOrFail(t).NoVMCookies {
		t.Fatal("default no_vm_cookies = true, want false")
	}
	writeConfig(t, "no_vm_cookies = true\n")
	if !configOrFail(t).NoVMCookies {
		t.Fatal("the config file no_vm_cookies was not applied")
	}
	t.Setenv("JGET_NO_VM_COOKIES", "0")
	if configOrFail(t).NoVMCookies {
		t.Fatal("JGET_NO_VM_COOKIES=0 did not beat the config file")
	}
	var out, errOut bytes.Buffer
	if code := Main([]string{"--print-config", "--no-vm-cookies"}, &out, &errOut); code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "no_vm_cookies = true") {
		t.Fatalf("the flag lost against the environment:\n%s", out.String())
	}
}

// writeConfig writes body as the located XDG config file under the temp home.
func writeConfig(t *testing.T, body string) {
	t.Helper()
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), Tool.Dir, Tool.File)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// configOrFail resolves the configuration the search order picks.
func configOrFail(t *testing.T) Config {
	t.Helper()
	loc, err := locate("")
	if err != nil {
		t.Fatalf("locate config: %v", err)
	}
	c := Default()
	if err := c.loadFile(loc.Path); err != nil {
		t.Fatalf("load config: %v", err)
	}
	c.applyEnv()
	return c
}

func TestEngineIdleResolvesFromFileEnvAndFlag(t *testing.T) {
	dir := inTempHome(t)
	cfgPath := filepath.Join(dir, "config", "jget", "settings.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("engine_idle = \"2h\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := configOrFail(t)
	if c.EngineIdle.Duration != 2*time.Hour {
		t.Fatalf("config file engine_idle = %s, want 2h", c.EngineIdle)
	}
	t.Setenv("JGET_ENGINE_IDLE", "90m")
	if c := configOrFail(t); c.EngineIdle.Duration != 90*time.Minute {
		t.Fatalf("JGET_ENGINE_IDLE = %s, want 90m", c.EngineIdle)
	}
	var out, errOut bytes.Buffer
	if code := Main([]string{"--print-config", "--engine-idle", "45m"}, &out, &errOut); code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "engine_idle = '45m0s'") {
		t.Fatalf("the flag lost against the environment:\n%s", out.String())
	}
}

func TestEngineIdleDefaultsToOneHour(t *testing.T) {
	inTempHome(t)
	if got := configOrFail(t).EngineIdle.Duration; got != time.Hour {
		t.Fatalf("engine_idle default = %s, want 1h", got)
	}
}

func TestEngineIdleZeroIsAccepted(t *testing.T) {
	inTempHome(t)
	if got := configOrFail(t).EngineIdle.Duration; got != time.Hour {
		t.Fatalf("engine_idle default = %s, want 1h", got)
	}
	t.Setenv("JGET_ENGINE_IDLE", "0s")
	if got := configOrFail(t).EngineIdle.Duration; got != 0 {
		t.Fatalf("JGET_ENGINE_IDLE=0s = %s, want 0", got)
	}
}

func TestBadEngineIdleEnvironmentExitsTwo(t *testing.T) {
	inTempHome(t)
	t.Setenv("JGET_ENGINE_IDLE", "whenever")
	var out, errOut bytes.Buffer
	if code := Main([]string{"version"}, &out, &errOut); code != int(errs.Usage) {
		t.Fatalf("exit = %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), "bad duration") {
		t.Fatalf("stderr = %q, want the bad duration message", errOut.String())
	}
}

func TestValidateRejectsNegativeEngineIdle(t *testing.T) {
	inTempHome(t)
	t.Setenv("JGET_ENGINE_IDLE", "-5m")
	var out, errOut bytes.Buffer
	if code := Main([]string{"version"}, &out, &errOut); code != int(errs.Usage) {
		t.Fatalf("exit = %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), "--engine-idle") {
		t.Fatalf("stderr = %q, want the engine-idle message", errOut.String())
	}
}

func TestNoWarmEngineResolvesFromFileEnvAndFlag(t *testing.T) {
	dir := inTempHome(t)
	cfgPath := filepath.Join(dir, "config", "jget", "settings.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := configOrFail(t).NoWarmEngine; got {
		t.Fatalf("no_warm_engine default = %v, want false", got)
	}
	if err := os.WriteFile(cfgPath, []byte("no_warm_engine = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := configOrFail(t).NoWarmEngine; !got {
		t.Fatal("config file no_warm_engine did not apply")
	}
	if err := os.WriteFile(cfgPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JGET_NO_WARM_ENGINE", "1")
	if got := configOrFail(t).NoWarmEngine; !got {
		t.Fatal("JGET_NO_WARM_ENGINE did not apply")
	}
	var out, errOut bytes.Buffer
	if code := Main([]string{"--print-config"}, &out, &errOut); code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "no_warm_engine = true") {
		t.Fatalf("verbose config lost the flag:\n%s", out.String())
	}
}
