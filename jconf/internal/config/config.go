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
	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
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
	// Vault names the secret store a reference may read. Decoding it here is free;
	// only backends() reads it, so a command that needs no credential stays offline.
	Vault VaultConfig `toml:"vault,omitempty"`
}

// VaultConfig is the [vault] table. It holds an address and never a secret value:
// the token arrives through the credential chain like any other.
type VaultConfig struct {
	VaultSettings
	Backends map[string]VaultSettings `toml:"backends,omitempty"`
}

// VaultSettings are the keys one vault table holds. [vault] and
// [vault.backends.<name>] share them, so one decoder covers both.
type VaultSettings struct {
	Address   string `toml:"address,omitempty"`
	Namespace string `toml:"namespace,omitempty"`
	CAFile    string `toml:"ca_file,omitempty"`
	KV        int    `toml:"kv,omitempty"`
	Timeout   string `toml:"timeout,omitempty"`
	Token     string `toml:"token,omitempty"`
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
	// vault is the file's [vault] table, which Load attaches so a reference in the
	// token can name a backend without ResolveToken taking a third argument.
	vault VaultConfig
}

// Load treats a caller-supplied path like an explicit config flag.
func Load(path string) (*Config, error) {
	return LoadLocation(libconfig.Location{Path: path, Trusted: true})
}

func LoadLocation(loc libconfig.Location) (*Config, error) {
	path := loc.Path
	raw, err := libconfig.ReadFile(loc)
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
		target.vault = cfg.Vault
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
// then a reference the file wrote, then the keyring, the environment and the file.
// A location that is not trusted never reaches outside the file, so a config
// cloned with a repository cannot redirect a token meant for somewhere else.
func (t *Target) ResolveToken(explicit string, trusted bool) error {
	switch {
	case explicit != "":
		t.resolved = explicit
	default:
		value, locked, err := t.credential(trusted)
		if err != nil {
			return err
		}
		t.resolved, t.locked = value, locked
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

// credential expands a reference the file wrote, which wins over every other
// source because the config named it; a literal keeps the keyring, environment
// and file order. The lock survives to the caller so the diagnostic names the
// manual unlock; the tool never unlocks and never prompts.
func (t *Target) credential(trusted bool) (value string, locked bool, err error) {
	vaults, err := t.vault.backends(trusted)
	if err != nil {
		return "", false, err
	}
	source, expanded, err := ref.Options{
		Trusted: trusted, Keyring: keychain, Vaults: vaults, Token: t.vault.token,
	}.ExpandResolved(tokenKey(t.Name), t.Token)
	if err != nil {
		return "", false, err
	}
	if source != "" {
		return expanded, false, nil
	}
	if !trusted {
		return expanded, false, nil
	}
	value, err = secret.Resolve(TokenEnv(t.Name), KeychainService, t.Name, expanded, keychain)
	return value, errors.Is(err, secret.ErrLocked), nil
}

// tokenKey names the config key a reference diagnostic quotes.
func tokenKey(name string) string { return "targets." + name + ".token" }

// token resolves the vault token through the credential chain only: never a flag,
// never persisted. VAULT_ADDR and VAULT_NAMESPACE stay unread, so a stray variable
// in the environment cannot redirect a credential.
func (v VaultConfig) token() (string, error) {
	return secret.Resolve("VAULT_TOKEN", "vault", "token", v.Token, keychain)
}

// backends turns the [vault] tables into the backends a reference may name. Only a
// trusted file declares one, so an untrusted config yields none.
func (v VaultConfig) backends(trusted bool) (map[string]ref.Backend, error) {
	if !trusted {
		return nil, nil
	}
	backends := map[string]ref.Backend{}
	if v.Address != "" {
		defaults, err := v.backend(defaultBackend)
		if err != nil {
			return nil, err
		}
		backends[ref.DefaultBackend] = defaults
	}
	for name, declared := range v.Backends {
		backend, err := declared.backend(name)
		if err != nil {
			return nil, err
		}
		backends[name] = backend
	}
	return backends, nil
}

// backend validates one vault table and turns it into a backend. An address is what
// makes the source configured; name only reaches a diagnostic.
func (s VaultSettings) backend(name string) (ref.Backend, error) {
	version, err := kvVersion(s.KV)
	if err != nil {
		return ref.Backend{}, errs.Wrap(errs.Config, err, "vault %s kv", name)
	}
	bound, err := vaultTimeout(s.Timeout)
	if err != nil {
		return ref.Backend{}, errs.Wrap(errs.Config, err, "vault %s timeout", name)
	}
	return ref.Backend{Name: name, Address: s.Address, Namespace: s.Namespace, CAFile: s.CAFile,
		Version: version, Timeout: bound}, nil
}

// defaultBackend names the bare [vault] table in a diagnostic.
const defaultBackend = "default"

// kvVersion defaults the engine layout to 2 and refuses any value but 1 or 2, so a
// typo cannot send a read down the wrong API path.
func kvVersion(kv int) (int, error) {
	switch kv {
	case 0:
		return 2, nil
	case 1, 2:
		return kv, nil
	}
	return 0, errors.New("must be 1 or 2")
}

// vaultTimeout parses one timeout, defaulting to the shared vault bound.
func vaultTimeout(raw string) (time.Duration, error) {
	if raw == "" {
		return ref.DefaultTimeout, nil
	}
	bound, err := time.ParseDuration(raw)
	if err != nil || bound <= 0 {
		return 0, errors.New("must be a positive duration")
	}
	return bound, nil
}

// CheckURL reports whether raw is an http(s) URL with a host.
func CheckURL(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && parsed.Host != "" && (parsed.Scheme == "http" || parsed.Scheme == "https")
}
