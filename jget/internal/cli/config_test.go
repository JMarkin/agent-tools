package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pelletier/go-toml/v2"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// inTempHome points every XDG directory at a fresh temp tree.
func inTempHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	// The loopback fixtures the CLI tests serve are otherwise blocked.
	t.Setenv("JGET_SSRF_ALLOWLIST", "127.0.0.1/32")
	return dir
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
	cfgPath := filepath.Join(dir, "config", "jget", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	body := "format = \"json\"\nmax_tokens = 100\ntimeout = \"5s\"\n"
	if err := os.WriteFile(cfgPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JGET_ARCHIVE_DIR", filepath.Join(dir, "archive"))
	c, err := LoadConfig()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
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
	c, err := LoadConfig()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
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
	cfgPath := filepath.Join(dir, "config", "jget", "config.toml")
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
	cfgPath := filepath.Join(dir, "config", "jget", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("verbose = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := LoadConfig(); err != nil || !c.Verbose {
		t.Fatalf("config file verbose = %t (err %v), want true", c.Verbose, err)
	}
	t.Setenv("JGET_VERBOSE", "0")
	if c, err := LoadConfig(); err != nil || c.Verbose {
		t.Fatalf("JGET_VERBOSE=0 verbose = %t (err %v), want false", c.Verbose, err)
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
	cfgPath := filepath.Join(dir, "config", "jget", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("max_stale = \"5m\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig()
	if err != nil || c.MaxStale.Duration != 5*time.Minute {
		t.Fatalf("config file max_stale = %s (err %v), want 5m", c.MaxStale, err)
	}
	t.Setenv("JGET_MAX_STALE", "1h")
	if c, err := LoadConfig(); err != nil || c.MaxStale.Duration != time.Hour {
		t.Fatalf("JGET_MAX_STALE max_stale = %s (err %v), want 1h", c.MaxStale, err)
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
	cfgPath := filepath.Join(dir, "config", "jget", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("firefox_profile = '/tmp/from-file'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := LoadConfig(); err != nil || c.FirefoxProfile != "/tmp/from-file" {
		t.Fatalf("config file firefox_profile = %q (err %v), want /tmp/from-file", c.FirefoxProfile, err)
	}
	t.Setenv("JGET_FIREFOX_PROFILE", "/tmp/from-env")
	if c, err := LoadConfig(); err != nil || c.FirefoxProfile != "/tmp/from-env" {
		t.Fatalf("JGET_FIREFOX_PROFILE firefox_profile = %q (err %v), want /tmp/from-env", c.FirefoxProfile, err)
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

// writeConfig writes body as config.toml under the temp config home.
func writeConfig(t *testing.T, body string) {
	t.Helper()
	path := filepath.Join(configHome(), "jget", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// configOrFail loads the config and fails the test on a broken file.
func configOrFail(t *testing.T) Config {
	t.Helper()
	c, err := LoadConfig()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	return c
}

func TestEngineIdleResolvesFromFileEnvAndFlag(t *testing.T) {
	dir := inTempHome(t)
	cfgPath := filepath.Join(dir, "config", "jget", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("engine_idle = \"2h\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig()
	if err != nil || c.EngineIdle.Duration != 2*time.Hour {
		t.Fatalf("config file engine_idle = %s (err %v), want 2h", c.EngineIdle, err)
	}
	t.Setenv("JGET_ENGINE_IDLE", "90m")
	if c, err := LoadConfig(); err != nil || c.EngineIdle.Duration != 90*time.Minute {
		t.Fatalf("JGET_ENGINE_IDLE = %s (err %v), want 90m", c.EngineIdle, err)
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
	cfgPath := filepath.Join(dir, "config", "jget", "config.toml")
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
