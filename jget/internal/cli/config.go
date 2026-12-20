package cli

import (
	"errors"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

// Tool names the directories, the file and the path override jget searches.
var Tool = libconfig.Tool{Project: ".jget", Dir: "jget", File: "settings.toml", Env: "JGET_CONFIG"}

// Duration is a time.Duration that parses from a TOML string such as "30s".
type Duration struct{ time.Duration }

// UnmarshalText parses a duration string.
func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	if err != nil {
		return errs.Wrap(errs.Usage, err, "bad duration %q", string(b))
	}
	d.Duration = v
	return nil
}

// MarshalText renders the duration in its Go syntax.
func (d Duration) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

// Config is the resolved configuration. Later sources win: defaults, then the
// config file, then JGET_* environment variables, then command-line flags.
type Config struct {
	ArchiveDir       string   `toml:"archive_dir"`
	StateDir         string   `toml:"state_dir"`
	Format           string   `toml:"format"`
	Meta             bool     `toml:"meta"`
	MaxTokens        int      `toml:"max_tokens"`
	MaxBodyBytes     int64    `toml:"max_body_bytes"`
	Timeout          Duration `toml:"timeout"`
	MaxStale         Duration `toml:"max_stale"`
	Proxy            string   `toml:"proxy"`
	Color            string   `toml:"color"`
	Cookies          string   `toml:"cookies"`
	FirefoxProfile   string   `toml:"firefox_profile"`
	Session          string   `toml:"session"`
	Focus            string   `toml:"focus"`
	NoImpersonate    bool     `toml:"no_impersonate"`
	HTTP3            bool     `toml:"http3"`
	NoCache          bool     `toml:"no_cache"`
	Refresh          bool     `toml:"refresh"`
	Offline          bool     `toml:"offline"`
	NoArchive        bool     `toml:"no_archive"`
	NoRaw            bool     `toml:"no_raw"`
	NoBrowser        bool     `toml:"no_browser"`
	CDPURL           string   `toml:"cdp_url"`
	BrowserPath      string   `toml:"browser_path"`
	KitesurfArtifact string   `toml:"kitesurf_artifact"`
	NoVMCookies      bool     `toml:"no_vm_cookies"`
	// EngineIdle is how long the warm engine machine may sit unused; 0 never stops it.
	EngineIdle       Duration         `toml:"engine_idle"`
	NoWarmEngine     bool             `toml:"no_warm_engine"`
	Archive          bool             `toml:"archive"`
	ArchiveRaw       bool             `toml:"archive_raw"`
	GuardAction      string           `toml:"guard_action"`
	GuardBypass      bool             `toml:"guard_bypass"`
	Verbose          bool             `toml:"verbose"`
	SSRFAllowPrivate bool             `toml:"ssrf_allow_private"`
	SSRFAllowlist    []string         `toml:"ssrf_allowlist"`
	Confluence       ConfluenceConfig `toml:"confluence"`
	CodeHosts        []CodeHostEntry  `toml:"code_hosts"`
	GitHub           GitHubConfig     `toml:"github"`
	Vault            VaultConfig      `toml:"vault,omitempty"`
	PrintConfig      bool             `toml:"-"`
	// maxStaleErr is a JGET_MAX_STALE that failed to parse; Validate reports it.
	maxStaleErr error
	// engineIdleErr is a JGET_ENGINE_IDLE that failed to parse; Validate reports it.
	engineIdleErr error
}

// ConfluenceConfig is the [[confluence.instances]] array the user file and the
// project file both decode; the loader keeps the two lists apart.
type ConfluenceConfig struct {
	Instances []InstanceEntry `toml:"instances"`
}

// VaultConfig is the [vault] table. It holds an address and never a token: the
// token arrives through the credential chain.
type VaultConfig struct {
	Address   string                  `toml:"address,omitempty"`
	Namespace string                  `toml:"namespace,omitempty"`
	CAFile    string                  `toml:"ca_file,omitempty"`
	KV        int                     `toml:"kv,omitempty"`
	Timeout   Duration                `toml:"timeout,omitempty"`
	Token     string                  `toml:"token,omitempty"`
	Backends  map[string]VaultBackend `toml:"backends,omitempty"`
}

// VaultBackend is one named [vault.backends.<name>] table.
type VaultBackend struct {
	Address   string   `toml:"address,omitempty"`
	Namespace string   `toml:"namespace,omitempty"`
	CAFile    string   `toml:"ca_file,omitempty"`
	KV        int      `toml:"kv,omitempty"`
	Timeout   Duration `toml:"timeout,omitempty"`
	Token     string   `toml:"token,omitempty"`
}

// backends turns the [vault] tables into the backends a reference may name. Only
// a trusted file declares one, so an untrusted config resolves no reference.
func (v VaultConfig) backends(trusted bool) map[string]ref.Backend {
	if !trusted || (v.Address == "" && len(v.Backends) == 0) {
		return nil
	}
	backends := map[string]ref.Backend{}
	if v.Address != "" {
		backends[ref.DefaultBackend] = ref.Backend{Name: "default", Address: v.Address,
			Namespace: v.Namespace, CAFile: v.CAFile, Version: v.KV, Timeout: v.Timeout.Duration}
	}
	for name, declared := range v.Backends {
		if declared.Address == "" {
			continue
		}
		backends[name] = ref.Backend{Name: name, Address: declared.Address,
			Namespace: declared.Namespace, CAFile: declared.CAFile, Version: declared.KV, Timeout: declared.Timeout.Duration}
	}
	return backends
}

// token resolves through the credential chain only. VAULT_ADDR and
// VAULT_NAMESPACE stay unread, so a stray variable cannot redirect a credential.
func (v VaultConfig) token(keychain secret.Lookup) (string, error) {
	return secret.Resolve("VAULT_TOKEN", "vault", "token", v.Token, keychain)
}

// CodeHostEntry is one [[code_hosts]] table: a code host deployment jget may
// read. Token is a secret: it never reaches argv, stdout, stderr or a log line.
type CodeHostEntry struct {
	Kind  string `toml:"kind"`
	URL   string `toml:"url"`
	Name  string `toml:"name"`
	Token string `toml:"token"`
}

// validate rejects a kind outside the four names and a url that is not a bare
// https origin, because the origin is what a credential is scoped to.
func (e CodeHostEntry) validate() error {
	if !knownKind(e.Kind) {
		return errs.New(errs.Usage, "bad code host kind %q, want one of %s", e.Kind, kindNames())
	}
	if _, err := e.origin(); err != nil {
		return err
	}
	return nil
}

// origin parses the declared url and returns it as an https origin.
func (e CodeHostEntry) origin() (*url.URL, error) {
	target, err := url.Parse(strings.TrimSpace(e.URL))
	bad := err != nil || target.Scheme != "https" || target.Host == "" || target.User != nil ||
		strings.Trim(target.Path, "/") != "" || target.RawQuery != "" || target.Fragment != ""
	if bad {
		return nil, errs.New(errs.Usage, "bad code host url %q, want https://host[:port] with no path, query or credential", scrubURL(e.URL))
	}
	return target, nil
}

// entry turns the declared table into the entry the fetcher reads.
func (e CodeHostEntry) entry() (fetch.Entry, error) {
	if err := e.validate(); err != nil {
		return fetch.Entry{}, err
	}
	target, err := e.origin()
	if err != nil {
		return fetch.Entry{}, err
	}
	// The base stays a bare origin: the fetcher matches a URL host against it.
	return fetch.Entry{
		Kind:  fetch.Kind(e.Kind),
		Base:  target.Scheme + "://" + strings.ToLower(target.Host),
		Name:  strings.TrimSpace(e.Name),
		Token: strings.TrimSpace(e.Token),
	}, nil
}

// knownKind reports whether the name is one of the four kinds jget reads.
func knownKind(name string) bool {
	for _, kind := range fetch.Kinds {
		if string(kind) == name {
			return true
		}
	}
	return false
}

// kindNames lists the accepted kinds in the order a usage error names them.
func kindNames() string {
	names := make([]string, 0, len(fetch.Kinds))
	for _, kind := range fetch.Kinds {
		names = append(names, string(kind))
	}
	return strings.Join(names, ", ")
}

// GitHubConfig is the credential of one GitHub deployment. Token is a secret:
// it never reaches argv, stdout, stderr or a log line.
type GitHubConfig struct {
	Token string `toml:"token"`
	Host  string `toml:"host"`
}

// host returns the declared deployment host, or github.com.
func (g GitHubConfig) host() string {
	if host := strings.ToLower(strings.TrimSpace(g.Host)); host != "" {
		return host
	}
	return "github.com"
}

// InstanceEntry names one confluence instance and the credential it uses.
// Token is a secret: it never reaches argv, stdout, stderr or a log line.
type InstanceEntry struct {
	URL   string `toml:"url"`
	Name  string `toml:"name"`
	User  string `toml:"user"`
	Token string `toml:"token"`
}

// Default returns the built-in configuration.
func Default() Config {
	return Config{
		ArchiveDir:   filepath.Join(libconfig.DataDir(), "jget", "archive"),
		StateDir:     filepath.Join(libconfig.StateDir(), "jget"),
		Format:       "md",
		MaxBodyBytes: 8 << 20,
		Timeout:      Duration{30 * time.Second},
		Color:        "auto",
		Cookies:      "auto",
		Archive:      true,
		ArchiveRaw:   true,
		GuardAction:  "redact",
		EngineIdle:   Duration{time.Hour},
	}
}

// locate resolves the config file: --config, then JGET_CONFIG, then the project
// settings, the XDG config directory and finally home. A missing file is not an
// error; an explicit path never falls through to a lower candidate.
func locate(explicit string) (libconfig.Location, error) {
	return libconfig.Locate(Tool, explicit)
}

// loadFile merges a TOML file into the config. A missing file is not an error.
func (c *Config) loadFile(loc libconfig.Location) error {
	b, err := libconfig.ReadFile(loc)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	probe := *c
	if err := toml.Unmarshal(b, &probe); err != nil {
		return err
	}
	*c = probe
	return nil
}

// applyEnv applies the documented JGET_* variables.
func (c *Config) applyEnv() {
	setString("JGET_ARCHIVE_DIR", &c.ArchiveDir)
	setString("JGET_STATE_DIR", &c.StateDir)
	setString("JGET_GUARD_ACTION", &c.GuardAction)
	setString("JGET_CDP_URL", &c.CDPURL)
	setString("JGET_BROWSER_PATH", &c.BrowserPath)
	setString("JGET_KITESURF_ARTIFACT", &c.KitesurfArtifact)
	setBool("JGET_NO_VM_COOKIES", &c.NoVMCookies)
	setBool("JGET_NO_WARM_ENGINE", &c.NoWarmEngine)
	if err := setDuration("JGET_ENGINE_IDLE", &c.EngineIdle); err != nil {
		c.engineIdleErr = err
	}
	setString("JGET_FIREFOX_PROFILE", &c.FirefoxProfile)
	setBool("JGET_ARCHIVE", &c.Archive)
	setBool("JGET_ARCHIVE_RAW", &c.ArchiveRaw)
	setBool("JGET_GUARD_BYPASS", &c.GuardBypass)
	setBool("JGET_VERBOSE", &c.Verbose)
	setBool("JGET_SSRF_ALLOW_PRIVATE", &c.SSRFAllowPrivate)
	if err := setDuration("JGET_MAX_STALE", &c.MaxStale); err != nil {
		c.maxStaleErr = err
	}
	if v, ok := os.LookupEnv("JGET_SSRF_ALLOWLIST"); ok {
		c.SSRFAllowlist = splitList(v)
	}
}

// parsedEnough reports the first value that failed to parse at load time.
func (c *Config) parsedEnough() error {
	if c.maxStaleErr != nil {
		return c.maxStaleErr
	}
	if c.engineIdleErr != nil {
		return c.engineIdleErr
	}
	return c.GitHub.validate()
}

// Validate rejects values the contract does not allow.
func (c *Config) Validate() error {
	if err := c.parsedEnough(); err != nil {
		return err
	}
	if !oneOf(c.Format, "md", "json", "jsonl") {
		return errs.New(errs.Usage, "bad --format %q, want md, json or jsonl", c.Format)
	}
	if !oneOf(c.Color, "auto", "always", "never") {
		return errs.New(errs.Usage, "bad --color %q, want auto, always or never", c.Color)
	}
	if !oneOf(c.GuardAction, "redact", "refuse") {
		return errs.New(errs.Usage, "bad guard action %q, want redact or refuse", c.GuardAction)
	}
	if c.MaxTokens < 0 {
		return errs.New(errs.Usage, "bad --max-tokens %d, want 0 or more", c.MaxTokens)
	}
	if c.MaxBodyBytes <= 0 {
		return errs.New(errs.Usage, "bad --max-body-bytes %d, want a positive number", c.MaxBodyBytes)
	}
	if c.Timeout.Duration <= 0 {
		return errs.New(errs.Usage, "bad --timeout %s, want a positive duration", c.Timeout)
	}
	if c.EngineIdle.Duration < 0 {
		return errs.New(errs.Usage, "bad --engine-idle %s, want 0 or more", c.EngineIdle)
	}
	return c.validateCodeHosts()
}

// validateCodeHosts rejects a declaration the contract does not allow.
func (c *Config) validateCodeHosts() error {
	for i, entry := range c.CodeHosts {
		if err := entry.validate(); err != nil {
			return errs.Wrap(errs.Usage, err, "code_hosts entry %d", i+1)
		}
	}
	return nil
}

// validate rejects a GitHub host that is not a bare deployment host.
func (g GitHubConfig) validate() error {
	host := strings.TrimSpace(g.Host)
	if host == "" {
		return nil
	}
	if strings.Contains(host, "://") || strings.ContainsAny(host, " \t/") || strings.Contains(host, "@") {
		return errs.New(errs.Config, "bad [github].host %q, want a host such as github.com", g.Host)
	}
	return nil
}

// Render prints the configuration with a note about the secrets it omits.
func (c Config) Render() (string, error) {
	c.Proxy = redactProxy(c.Proxy)
	c.Confluence.Instances = c.Confluence.redacted()
	c.CodeHosts = redactCodeHosts(c.CodeHosts)
	c.GitHub = c.GitHub.redacted()
	c.Vault = c.Vault.redacted()
	b, err := toml.Marshal(c)
	if err != nil {
		return "", err
	}
	return "# secrets are read from environment variables and never printed\n" + string(b), nil
}

func (v VaultConfig) redacted() VaultConfig {
	if v.Token != "" {
		v.Token = "REDACTED"
	}
	v.Backends = maps.Clone(v.Backends)
	for name, backend := range v.Backends {
		if backend.Token != "" {
			backend.Token = "REDACTED"
		}
		v.Backends[name] = backend
	}
	return v
}

// redacted copies the section with its token replaced, so --print-config cannot
// print a secret.
func (g GitHubConfig) redacted() GitHubConfig {
	if g.Token != "" {
		g.Token = "REDACTED"
	}
	return g
}

// redactCodeHosts copies the entries with their tokens replaced, so
// --print-config cannot print a secret.
func redactCodeHosts(entries []CodeHostEntry) []CodeHostEntry {
	if len(entries) == 0 {
		return nil
	}
	out := make([]CodeHostEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Token != "" {
			entry.Token = "REDACTED"
		}
		out = append(out, entry)
	}
	return out
}

// redacted copies the entries with their tokens replaced, so --print-config
// cannot print a secret.
func (c ConfluenceConfig) redacted() []InstanceEntry {
	if len(c.Instances) == 0 {
		return nil
	}
	out := make([]InstanceEntry, 0, len(c.Instances))
	for _, entry := range c.Instances {
		if entry.Token != "" {
			entry.Token = "REDACTED"
		}
		out = append(out, entry)
	}
	return out
}

// setString writes an environment value into dst when it is set.
func setString(key string, dst *string) {
	if v, ok := os.LookupEnv(key); ok {
		*dst = v
	}
}

// setBool writes an environment flag into dst; "0", "false" and "no" are false.
func setBool(key string, dst *bool) {
	v, ok := os.LookupEnv(key)
	if !ok {
		return
	}
	*dst = v != "0" && !strings.EqualFold(v, "false") && !strings.EqualFold(v, "no")
}

// setDuration parses an environment duration into dst, or returns the usage error.
func setDuration(key string, dst *Duration) error {
	v, ok := os.LookupEnv(key)
	if !ok {
		return nil
	}
	return dst.UnmarshalText([]byte(v))
}

// firstEnv returns the first non-empty environment value.
func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

// splitList splits a comma-separated value and drops empty items.
func splitList(v string) []string {
	out := make([]string, 0, 4)
	for _, item := range strings.Split(v, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// oneOf reports whether v is in the allowed set.
func oneOf(v string, allowed ...string) bool {
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}
