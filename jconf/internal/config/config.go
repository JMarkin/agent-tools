// Package config loads the TOML file and resolves targets from it and the environment.
package config

import (
	"errors"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

// EnvPath overrides the config file location.
const EnvPath = "JCONF_CONFIG"

// EnvTokenPrefix is the stem of the per-target token variable; see TokenEnv.
const EnvTokenPrefix = "JCONF_"

// KeychainService is the keychain service name holding jconf's tokens.
const KeychainService = "jconf"

// keychain reads one token from the keyring chain; tests swap the seam.
var keychain secret.Lookup = secret.Chain

// DefaultTimeout applies when a target sets none.
const DefaultTimeout = 30 * time.Second

// DefaultDownloadCap applies when a target sets no max_download.
const DefaultDownloadCap int64 = 50 << 20

// Config is the whole file.
type Config struct {
	Default string             `toml:"default"`
	Targets map[string]*Target `toml:"targets"`
}

// Target is one endpoint the CLI talks to.
type Target struct {
	Name        string `toml:"-"`
	URL         string `toml:"url"`
	Token       string `toml:"token,omitempty"`
	Timeout     string `toml:"timeout,omitempty"`
	MaxDownload string `toml:"max_download,omitempty"`
	// resolved is the token chosen from the flag, the environment, the keychain
	// or the file; ResolveToken sets it and Secret never falls back past it.
	resolved string
	// locked reports a keyring that refused the read, so the no-token diagnostic
	// can name the unlock the user performs outside this tool.
	locked bool
}

// Load reads and validates the file at path.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- path comes from the user's env or home.
	if errors.Is(err, os.ErrNotExist) {
		return nil, errs.New(errs.Config, "no config at %s", path).
			WithHint("run `jconf config init`, or set %s", EnvPath)
	}
	if err != nil {
		return nil, errs.Wrap(errs.Config, err, "read config %s", path)
	}
	var cfg Config
	if err := toml.Unmarshal(raw, &cfg); err != nil {
		return nil, errs.Wrap(errs.Config, err, "parse config %s", path)
	}
	for name, target := range cfg.Targets {
		target.Name = name
		if target.URL == "" {
			return nil, errs.New(errs.Config, "target %q has no url", name)
		}
		if _, err := target.Duration(); err != nil {
			return nil, errs.Wrap(errs.Config, err, "target %q timeout", name)
		}
	}
	if cfg.Default != "" {
		if _, ok := cfg.Targets[cfg.Default]; !ok {
			return nil, errs.New(errs.Config, "default target %q is not defined", cfg.Default)
		}
	}
	return &cfg, nil
}

// Duration parses the target timeout, defaulting when it is empty.
func (t *Target) Duration() (time.Duration, error) {
	if t.Timeout == "" {
		return DefaultTimeout, nil
	}
	return time.ParseDuration(t.Timeout)
}

// DownloadCap parses max_download: a plain byte count, empty means 50 MiB.
func (t *Target) DownloadCap() (int64, error) {
	value := strings.TrimSpace(t.MaxDownload)
	if value == "" {
		return DefaultDownloadCap, nil
	}
	limit, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, err
	}
	if limit <= 0 {
		return 0, errors.New("must be a positive byte count")
	}
	return limit, nil
}

// Validate checks the resolved target before any request; every failure is a config error.
func (t *Target) Validate() error {
	if !CheckURL(t.URL) {
		return errs.New(errs.Config, "target %q url %q must be an http(s) URL", t.Name, t.URL)
	}
	if t.Secret() == "" {
		return errs.New(errs.Config, "target %q has no token", t.Name).
			WithHint("set %s or add token to the config", TokenEnv(t.Name))
	}
	if err := t.adoptToken(); err != nil {
		return err
	}
	if _, err := t.Duration(); err != nil {
		return errs.Wrap(errs.Config, err, "target %q timeout", t.Name)
	}
	if _, err := t.DownloadCap(); err != nil {
		return errs.Wrap(errs.Config, err, "target %q max_download", t.Name)
	}
	return nil
}

// adoptToken rejects a credential the scrubber cannot mask and registers the rest,
// so no diagnostic can print it.
func (t *Target) adoptToken() error {
	token := t.Secret()
	if token == "" {
		return nil
	}
	if len(token) < liberrs.RedactionFloor {
		return errs.New(errs.Config, "target %q token is %d characters, shorter than the %d character redaction floor",
			t.Name, len(token), liberrs.RedactionFloor).
			WithHint("use a token of at least %d characters, so diagnostics can mask it", liberrs.RedactionFloor)
	}
	liberrs.Register(token)
	return nil
}

// Pick resolves a target by name; an empty name takes the default, then the only target.
func (c *Config) Pick(name string) (*Target, error) {
	if name == "" {
		name = c.Default
	}
	if name == "" && len(c.Targets) == 1 {
		for _, target := range c.Targets {
			return target, nil
		}
	}
	if name == "" {
		return nil, errs.New(errs.Usage, "no target selected (configured: %s)", c.names()).
			WithHint("pass --target or set default in the config")
	}
	target, ok := c.Targets[name]
	if !ok {
		return nil, errs.New(errs.Usage, "unknown target %q (configured: %s)", name, c.names()).
			WithHint("pass --target with one of the names above")
	}
	return target, nil
}

// names lists the configured target names, sorted, for a usage error.
func (c *Config) names() string {
	names := make([]string, 0, len(c.Targets))
	for name := range c.Targets {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// TokenEnv builds the env variable that overrides a target token.
func TokenEnv(name string) string { return libconfig.EnvName(Tool, name, "TOKEN") }

// Secret returns the target token: the resolved source when ResolveToken ran,
// otherwise the environment, then the file value.
func (t *Target) Secret() string {
	if t.resolved != "" {
		return t.resolved
	}
	if value := os.Getenv(TokenEnv(t.Name)); value != "" {
		return value
	}
	return t.Token
}

// ResolveToken picks the token from the first allowed source: the explicit flag,
// then the keyring, then the environment, then the file. A location that is not
// trusted never reaches outside the file, so a config cloned with a repository
// cannot redirect a token that was meant for somewhere else.
func (t *Target) ResolveToken(explicit string, trusted bool) error {
	switch {
	case explicit != "":
		t.resolved = explicit
	case trusted:
		t.resolved, t.locked = t.trustedToken()
	default:
		t.resolved = t.Token
	}
	if t.resolved != "" {
		return nil
	}
	if !trusted && os.Getenv(TokenEnv(t.Name)) != "" {
		return errs.New(errs.Config, "target %q takes its token from the environment, which a discovered config cannot", t.Name).
			WithHint("pass --token, or name a trusted config with --config or %s, where %s applies", EnvPath, TokenEnv(t.Name))
	}
	if t.locked {
		return errs.New(errs.Config, "target %q has no token, the keyring is locked", t.Name).
			WithHint("run `rbw unlock` in your own terminal, or set %s", TokenEnv(t.Name))
	}
	return errs.New(errs.Config, "target %q has no token", t.Name).
		WithHint("add token to the config, pass --token, or set %s for a trusted config (--config or %s)", TokenEnv(t.Name), EnvPath)
}

// trustedToken reads the keyring, then the environment, then the file. The lock
// survives to the caller so the diagnostic names the manual unlock; the tool
// never unlocks and never prompts.
func (t *Target) trustedToken() (value string, locked bool) {
	value, err := keychain(KeychainService, t.Name)
	if err == nil && value != "" {
		return value, false
	}
	if env := os.Getenv(TokenEnv(t.Name)); env != "" {
		return env, false
	}
	return t.Token, errors.Is(err, secret.ErrLocked)
}

// CheckURL reports whether raw is an http(s) URL with a host.
func CheckURL(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && parsed.Host != "" && (parsed.Scheme == "http" || parsed.Scheme == "https")
}
