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
)

// EnvPath overrides the config file location.
const EnvPath = "JCONF_CONFIG"

// EnvTokenPrefix + upper-cased target name + "_TOKEN" wins over the file, so
// secrets need not sit in it.
const EnvTokenPrefix = "JCONF_"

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
}

// Load reads and validates the file at path.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- path comes from the user's env or home.
	if errors.Is(err, os.ErrNotExist) {
		return nil, errs.New(errs.Config, "no config at %s", path).
			WithHint("create the file or set %s", EnvPath)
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
	if _, err := t.Duration(); err != nil {
		return errs.Wrap(errs.Config, err, "target %q timeout", t.Name)
	}
	if _, err := t.DownloadCap(); err != nil {
		return errs.Wrap(errs.Config, err, "target %q max_download", t.Name)
	}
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

// tokenEnv builds the env variable that overrides a target token.
func TokenEnv(name string) string {
	return EnvTokenPrefix + strings.ToUpper(strings.NewReplacer("-", "_", ".", "_").Replace(name)) + "_TOKEN"
}

// Secret returns the target token: the environment first, then the file value.
func (t *Target) Secret() string {
	if value := os.Getenv(TokenEnv(t.Name)); value != "" {
		return value
	}
	return t.Token
}

// EnvOnly reports whether the token would come from the environment alone.
func (t *Target) EnvOnly() bool {
	return t.Token == "" && os.Getenv(TokenEnv(t.Name)) != ""
}

// CheckURL reports whether raw is an http(s) URL with a host.
func CheckURL(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && parsed.Host != "" && (parsed.Scheme == "http" || parsed.Scheme == "https")
}
