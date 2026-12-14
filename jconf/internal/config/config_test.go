package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

// write puts a config file into a temp dir and returns its path.
func write(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestLoadValid(t *testing.T) {
	cfg, err := Load(write(t, `
default = "prod"

[targets.prod]
url = "https://example.com"
timeout = "5s"

[targets.dev]
url = "https://dev.example.com"
`))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	target, err := cfg.Pick("")
	if err != nil {
		t.Fatalf("Pick default: %v", err)
	}
	if target.Name != "prod" {
		t.Fatalf("target = %q, want prod", target.Name)
	}
	if d, err := target.Duration(); err != nil || d.String() != "5s" {
		t.Fatalf("duration = %v, %v", d, err)
	}
}

func TestLoadMissingIsConfigCode(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "absent.toml"))
	if code := errs.CodeOf(err); code != errs.Config {
		t.Fatalf("code = %d, want %d (%v)", code, errs.Config, err)
	}
}

func TestLoadRejectsBrokenTargets(t *testing.T) {
	cases := map[string]string{
		"no url":      "[targets.x]\n",
		"bad timeout": "[targets.x]\nurl = \"https://example.com\"\ntimeout = \"soon\"\n",
		"bad default": "default = \"ghost\"\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(write(t, body)); errs.CodeOf(err) != errs.Config {
				t.Fatalf("err = %v, want config code", err)
			}
		})
	}
}

func TestLoadReadsMaxDownload(t *testing.T) {
	cfg, err := Load(write(t, "[targets.prod]\nurl = \"https://example.com\"\nmax_download = \"1048576\"\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	limit, err := cfg.Targets["prod"].DownloadCap()
	if err != nil || limit != 1<<20 {
		t.Fatalf("DownloadCap = %d, %v, want %d", limit, err, 1<<20)
	}
}

func TestDownloadCap(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  int64
		ok    bool
	}{
		{"empty takes the default", "", DefaultDownloadCap, true},
		{"plain byte count", "1048576", 1 << 20, true},
		{"size suffix is rejected", "50MB", 0, false},
		{"zero", "0", 0, false},
		{"negative", "-1", 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := &Target{Name: "t", MaxDownload: tc.value}
			got, err := target.DownloadCap()
			if !tc.ok {
				if err == nil {
					t.Fatalf("DownloadCap(%q) = %d, want an error", tc.value, got)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("DownloadCap(%q) = %d, %v, want %d", tc.value, got, err, tc.want)
			}
		})
	}
}

func TestValidate(t *testing.T) {
	t.Setenv(EnvTokenPrefix+"ENV_ONLY_TOKEN", "from-env")
	cases := []struct {
		name   string
		target Target
		want   errs.Code
	}{
		{"valid", Target{Name: "ok", URL: "https://example.com/wiki", Token: "tok"}, errs.OK},
		{"token only in env", Target{Name: "env-only", URL: "https://example.com"}, errs.OK},
		{"no token", Target{Name: "naked", URL: "https://example.com"}, errs.Config},
		{"no scheme", Target{Name: "bare", URL: "example.com", Token: "tok"}, errs.Config},
		{"not http", Target{Name: "ftp", URL: "ftp://example.com", Token: "tok"}, errs.Config},
		{"unparseable url", Target{Name: "junk", URL: "://bad", Token: "tok"}, errs.Config},
		{"empty url", Target{Name: "empty", Token: "tok"}, errs.Config},
		{"bad timeout", Target{Name: "slow", URL: "https://example.com", Token: "tok", Timeout: "soon"}, errs.Config},
		{
			"bad download cap",
			Target{Name: "cap", URL: "https://example.com", Token: "tok", MaxDownload: "50MB"},
			errs.Config,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.target.Validate()
			if code := errs.CodeOf(err); code != tc.want {
				t.Fatalf("code = %d, want %d (%v)", code, tc.want, err)
			}
			var typed *errs.Error
			if tc.want != errs.OK && !errors.As(err, &typed) {
				t.Fatalf("err = %v, want *errs.Error", err)
			}
		})
	}
}

func TestPick(t *testing.T) {
	cfg := &Config{Targets: map[string]*Target{
		"only": {Name: "only", URL: "https://example.com"},
	}}
	target, err := cfg.Pick("")
	if err != nil || target.Name != "only" {
		t.Fatalf("single target: %v, %v", target, err)
	}
	cfg.Default = "only"
	_, err = cfg.Pick("ghost")
	if errs.CodeOf(err) != errs.Usage {
		t.Fatalf("unknown target code = %d, want %d (%v)", errs.CodeOf(err), errs.Usage, err)
	}
	if !strings.Contains(err.Error(), "only") {
		t.Fatalf("unknown target must list the configured names: %v", err)
	}
}

func TestPickWithoutSelection(t *testing.T) {
	cfg := &Config{Targets: map[string]*Target{
		"alpha": {Name: "alpha"},
		"beta":  {Name: "beta"},
	}}
	_, err := cfg.Pick("")
	if errs.CodeOf(err) != errs.Usage {
		t.Fatalf("unset target code = %d, want %d (%v)", errs.CodeOf(err), errs.Usage, err)
	}
	for _, name := range []string{"alpha", "beta"} {
		if !strings.Contains(err.Error(), name) {
			t.Fatalf("unset target must list %q: %v", name, err)
		}
	}
}

func TestSecretPrefersEnv(t *testing.T) {
	t.Setenv(EnvTokenPrefix+"MY_TARGET_TOKEN", "from-env")
	target := &Target{Name: "my-target", Token: "from-file"}
	if got := target.Secret(); got != "from-env" {
		t.Fatalf("Secret = %q, want from-env", got)
	}
}

// stubKeychain fakes the OS keychain and records who was asked.
func stubKeychain(t *testing.T, value string) *[]string {
	t.Helper()
	asked := &[]string{}
	prev := keychain
	keychain = func(service, account string) (string, error) {
		*asked = append(*asked, service+"/"+account)
		return value, nil
	}
	t.Cleanup(func() { keychain = prev })
	return asked
}

func TestResolveTokenPrefersTheFlag(t *testing.T) {
	t.Setenv(TokenEnv("unit"), "from-env")
	target := &Target{Name: "unit", Token: "from-file"}
	if err := target.ResolveToken("from-flag", true); err != nil {
		t.Fatalf("ResolveToken: %v", err)
	}
	if got := target.Secret(); got != "from-flag" {
		t.Fatalf("Secret = %q, want the flag", got)
	}
}

func TestResolveTokenIgnoresEnvForADiscoveredConfig(t *testing.T) {
	t.Setenv(TokenEnv("unit"), "from-env")
	target := &Target{Name: "unit", URL: "https://example.com", Token: "from-file"}
	if err := target.ResolveToken("", false); err != nil {
		t.Fatalf("ResolveToken: %v", err)
	}
	if got := target.Secret(); got != "from-file" {
		t.Fatalf("Secret = %q, want the file token", got)
	}
}

func TestResolveTokenRefusesEnvForADiscoveredConfig(t *testing.T) {
	t.Setenv(TokenEnv("unit"), "from-env")
	target := &Target{Name: "unit", URL: "https://example.com"}
	err := target.ResolveToken("", false)
	if errs.CodeOf(err) != errs.Config {
		t.Fatalf("code = %d, want %d (%v)", errs.CodeOf(err), errs.Config, err)
	}
	for _, fragment := range []string{"environment", TokenEnv("unit"), EnvPath, "--token"} {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("error %q does not name %q", err, fragment)
		}
	}
}

func TestResolveTokenUsesTheKeychain(t *testing.T) {
	t.Setenv(TokenEnv("unit"), "")
	asked := stubKeychain(t, "from-keychain")
	target := &Target{Name: "unit"}
	if err := target.ResolveToken("", true); err != nil {
		t.Fatalf("ResolveToken: %v", err)
	}
	if got := target.Secret(); got != "from-keychain" {
		t.Fatalf("Secret = %q, want the keychain value", got)
	}
	if len(*asked) != 1 || (*asked)[0] != KeychainService+"/unit" {
		t.Fatalf("keychain asked %v, want one lookup for the target", *asked)
	}
}

func TestResolveTokenFailsADiscoveredConfigWithoutAToken(t *testing.T) {
	t.Setenv(TokenEnv("unit"), "")
	target := &Target{Name: "unit", URL: "https://example.com"}
	err := target.ResolveToken("", false)
	if errs.CodeOf(err) != errs.Config {
		t.Fatalf("code = %d, want %d (%v)", errs.CodeOf(err), errs.Config, err)
	}
	for _, fragment := range []string{"has no token", TokenEnv("unit"), EnvPath} {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("error %q does not name %q", err, fragment)
		}
	}
}

// TestResolveTokenNamesTheManualUnlock covers FR-020: a locked vault is a
// diagnostic, never something jconf retries or unlocks.
func TestResolveTokenNamesTheManualUnlock(t *testing.T) {
	t.Setenv(TokenEnv("unit"), "")
	prev := keychain
	keychain = func(string, string) (string, error) { return "", secret.ErrLocked }
	t.Cleanup(func() { keychain = prev })
	target := &Target{Name: "unit", URL: "https://example.com"}

	err := target.ResolveToken("", true)
	if errs.CodeOf(err) != errs.Config {
		t.Fatalf("code = %d, want %d (%v)", errs.CodeOf(err), errs.Config, err)
	}
	for _, fragment := range []string{"keyring is locked", "rbw unlock", TokenEnv("unit")} {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("error %q does not name %q", err, fragment)
		}
	}
}

func TestResolveTokenKeepsTheFileTokenOutsideTheKeychain(t *testing.T) {
	t.Setenv(TokenEnv("unit"), "")
	asked := stubKeychain(t, "")
	target := &Target{Name: "unit", Token: "from-file"}
	if err := target.ResolveToken("", true); err != nil {
		t.Fatalf("ResolveToken: %v", err)
	}
	if got := target.Secret(); got != "from-file" {
		t.Fatalf("Secret = %q, want the file token", got)
	}
	if len(*asked) != 1 {
		t.Fatalf("keychain asked %d times, want it as the second source", len(*asked))
	}
}

// TestShortTokenIsAConfigError covers FR-001/AC-08: no credential exists that the
// scrubber cannot mask, so a token under the floor fails before any request.
func TestShortTokenIsAConfigError(t *testing.T) {
	defer liberrs.ResetSecrets()
	cases := []struct {
		name  string
		token string
		setup func(t *testing.T, target *Target)
	}{
		{"file token", "", func(t *testing.T, target *Target) {
			t.Helper()
			t.Setenv(TokenEnv("unit"), "")
			target.Token = "ab"
			if err := target.ResolveToken("", true); err != nil {
				t.Fatalf("ResolveToken: %v", err)
			}
		}},
		{"env token", "", func(t *testing.T, target *Target) {
			t.Helper()
			t.Setenv(TokenEnv("unit"), "ab")
			if err := target.ResolveToken("", true); err != nil {
				t.Fatalf("ResolveToken: %v", err)
			}
		}},
		{"flag token", "", func(t *testing.T, target *Target) {
			t.Helper()
			t.Setenv(TokenEnv("unit"), "")
			if err := target.ResolveToken("ab", false); err != nil {
				t.Fatalf("ResolveToken: %v", err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := &Target{Name: "unit", URL: "https://example.com"}
			tc.setup(t, target)

			err := target.Validate()
			if code := errs.CodeOf(err); code != errs.Config {
				t.Fatalf("code = %d, want %d (%v)", code, errs.Config, err)
			}
			for _, fragment := range []string{"2 characters", "redaction floor", "at least 3"} {
				if !strings.Contains(err.Error(), fragment) {
					t.Fatalf("error %q does not name %q", err, fragment)
				}
			}
		})
	}
}

// TestValidateRegistersTheToken pins the scrubber side of AC-08: a token at the
// floor is accepted and masked, never carried into a diagnostic.
func TestValidateRegistersTheToken(t *testing.T) {
	liberrs.ResetSecrets()
	defer liberrs.ResetSecrets()
	t.Setenv(TokenEnv("unit"), "")
	target := &Target{Name: "unit", URL: "https://example.com", Token: "abc"}
	if err := target.ResolveToken("", false); err != nil {
		t.Fatalf("ResolveToken: %v", err)
	}
	if err := target.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if got, want := liberrs.Scrub("bearer abc sent"), "bearer ******** sent"; got != want {
		t.Fatalf("Scrub() = %q, want %q", got, want)
	}
}

// TestResolveTokenExpandsAReference covers T011: a token written as a reference
// resolves, and the file still holds no secret.
func TestResolveTokenExpandsAReference(t *testing.T) {
	t.Setenv(TokenEnv("unit"), "")
	t.Setenv("JCONF_TEST_TOKEN", "from-env")
	stubKeychain(t, "from-keychain")
	target := &Target{Name: "unit", URL: "https://example.com", Token: "{{env:JCONF_TEST_TOKEN}}"}

	if err := target.ResolveToken("", true); err != nil {
		t.Fatalf("ResolveToken: %v", err)
	}
	if got := target.Secret(); got != "from-env" {
		t.Fatalf("Secret = %q, want the referenced value", got)
	}
}

// TestResolveTokenPrefersAReferenceOverTheKeychain covers FR-006: the config named
// a source, so the existing order does not apply.
func TestResolveTokenPrefersAReferenceOverTheKeychain(t *testing.T) {
	t.Setenv(TokenEnv("unit"), "from-env")
	stubKeychain(t, "from-keychain")
	target := &Target{Name: "unit", URL: "https://example.com", Token: "{{keyring:jconf/unit}}"}

	if err := target.ResolveToken("", true); err != nil {
		t.Fatalf("ResolveToken: %v", err)
	}
	if got := target.Secret(); got != "from-keychain" {
		t.Fatalf("Secret = %q, want the referenced source", got)
	}
}

// TestResolveTokenReportsAnUnresolvableReference covers FR-005: no empty token and
// no silent fallthrough to another source.
func TestResolveTokenReportsAnUnresolvableReference(t *testing.T) {
	t.Setenv(TokenEnv("unit"), "from-env")
	stubKeychain(t, "from-keychain")
	target := &Target{Name: "unit", URL: "https://example.com", Token: "{{env:JCONF_TEST_ABSENT}}"}

	err := target.ResolveToken("", true)
	if err == nil {
		t.Fatal("ResolveToken succeeded on a reference with no value")
	}
	// Another source must not answer for a reference that failed.
	if target.resolved != "" {
		t.Fatalf("resolved = %q, a reference must not fall through", target.resolved)
	}
	// FR-005: the diagnostic names the source and the reference.
	for _, fragment := range []string{"env", "JCONF_TEST_ABSENT"} {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("error %q does not name %q", err, fragment)
		}
	}
}

// TestResolveTokenRefusesAReferenceInAnUntrustedConfig covers FR-016.
func TestResolveTokenRefusesAReferenceInAnUntrustedConfig(t *testing.T) {
	t.Setenv(TokenEnv("unit"), "")
	stubKeychain(t, "from-keychain")
	target := &Target{Name: "unit", URL: "https://example.com", Token: "{{keyring:jconf/unit}}"}

	if err := target.ResolveToken("", false); err == nil {
		t.Fatal("an untrusted config resolved a keyring reference")
	}
}

func TestVaultBackendsDefaultsAndLimits(t *testing.T) {
	t.Run("kv defaults to 2 and the timeout to 5s", func(t *testing.T) {
		backend, err := VaultSettings{Address: "https://vault.example.com"}.backend("default")
		if err != nil {
			t.Fatal(err)
		}
		if backend.Version != 2 || backend.Timeout == 0 {
			t.Fatalf("backend = %+v, want kv 2 and a bound", backend)
		}
	})

	t.Run("only kv 1 or 2 is a layout", func(t *testing.T) {
		for _, kv := range []int{0, 3, -1} {
			if _, err := (VaultSettings{Address: "https://vault.example.com", KV: kv}).backend("default"); kv != 0 && err == nil {
				t.Fatalf("kv %d was accepted", kv)
			}
		}
	})
}

// TestVaultBackendsNeedATrustedFile covers the contract: a project-local file may
// reference a backend, never declare one.
func TestVaultBackendsNeedATrustedFile(t *testing.T) {
	declared := VaultConfig{VaultSettings: VaultSettings{Address: "https://vault.example.com"},
		Backends: map[string]VaultSettings{"dev": {Address: "https://dev.example.com"}}}

	backends, err := declared.backends(false)
	if err != nil {
		t.Fatal(err)
	}
	if len(backends) != 0 {
		t.Fatalf("an untrusted file declared %d backend(s)", len(backends))
	}
	backends, err = declared.backends(true)
	if err != nil {
		t.Fatal(err)
	}
	if len(backends) != 2 {
		t.Fatalf("backends = %v, want the default and the named one", backends)
	}
}
