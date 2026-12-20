// Package config loads the accounts file and builds backend settings from it.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
)

// EnvPath overrides the config file location.
const EnvPath = "JMMMAIL_CONFIG"

// Tool puts jmmail on the shared search order: --config, JMMMAIL_CONFIG,
// ./.jmmail/config.toml, XDG, then ~/.config. Prefix keeps the historical
// JMMMAIL_... secret variable names.
var Tool = libconfig.Tool{
	Project: ".jmmail",
	Dir:     "jmmail",
	File:    "config.toml",
	Env:     EnvPath,
	Prefix:  "JMMMAIL",
}

// Defaults apply when the account leaves a field empty.
const (
	DefaultProtocol        = "ews"
	DefaultKeychainService = "jmmail"
	DefaultBodyDays        = 30
	DefaultSyncInterval    = "5m"
	DefaultMaxCachedMIME   = "1MiB"
	DefaultBusyTimeout     = "10s"
	DefaultIMAPPort        = 993
)

// Config is the whole file.
type Config struct {
	DefaultAccount string              `toml:"default_account"`
	Accounts       map[string]*Account `toml:"accounts"`
	Vault          VaultConfig         `toml:"vault,omitempty"`
}

// VaultConfig is the [vault] table: where a {{vault:...}} reference reads. The
// token is a credential like any other, so the chain answers it and no flag does.
type VaultConfig struct {
	Address   string                  `toml:"address,omitempty"`
	Namespace string                  `toml:"namespace,omitempty"`
	CAFile    string                  `toml:"ca_file,omitempty"`
	KV        int                     `toml:"kv,omitempty"`
	Timeout   Duration                `toml:"timeout,omitempty"`
	Token     string                  `toml:"token,omitempty"`
	Backends  map[string]VaultBackend `toml:"backends,omitempty"`
}

// VaultBackend is one named [vault.backends.<name>] table. It carries no token:
// the tool resolves one vault token through the credential chain.
type VaultBackend struct {
	Address   string   `toml:"address,omitempty"`
	Namespace string   `toml:"namespace,omitempty"`
	CAFile    string   `toml:"ca_file,omitempty"`
	KV        int      `toml:"kv,omitempty"`
	Timeout   Duration `toml:"timeout,omitempty"`
}

// Duration is a time.Duration that reads from a TOML string such as "30s".
type Duration struct{ time.Duration }

// UnmarshalText parses a duration string.
func (d *Duration) UnmarshalText(b []byte) error {
	value, err := time.ParseDuration(string(b))
	if err != nil {
		return errs.Config("bad duration %q", string(b))
	}
	d.Duration = value
	return nil
}

// MarshalText renders the duration in its Go syntax.
func (d Duration) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

// Account is one mailbox; Protocol selects which backend section is used.
type Account struct {
	Name             string   `toml:"-"`
	Protocol         string   `toml:"protocol"`
	Email            string   `toml:"email"`
	Password         string   `toml:"password"`
	KeychainService  string   `toml:"keychain_service"`
	Folders          []string `toml:"folders"`
	BodyDays         int      `toml:"body_days"`
	SyncInterval     string   `toml:"sync_interval"`
	CacheBusyTimeout string   `toml:"cache_busy_timeout"`
	MaxCachedMIME    string   `toml:"max_cached_mime"`
	EWS              *EWS     `toml:"ews"`
	IMAP             *IMAP    `toml:"imap"`
}

// EWS holds the Exchange endpoint settings. URL has no default on purpose.
type EWS struct {
	URL           string   `toml:"url"`
	Domain        string   `toml:"domain"`
	Auth          []string `toml:"auth"`
	TLSSkipVerify bool     `toml:"tls_skip_verify"`
}

// IMAP holds the IMAP endpoint settings.
type IMAP struct {
	Host          string `toml:"host"`
	Port          int    `toml:"port"`
	TLS           string `toml:"tls"`
	Username      string `toml:"username"`
	TLSSkipVerify bool   `toml:"tls_skip_verify"`
}

// Path returns the config file when no --config flag was given.
func Path() string {
	location, err := Locate("")
	if err != nil {
		return filepath.Join(Tool.Project, Tool.File)
	}
	return location.Path
}

// Locate resolves the config file without reading it. Only an explicit path or
// one in XDG or home is trusted to receive env and keychain secrets.
func Locate(explicit string) (libconfig.Location, error) {
	return libconfig.Locate(Tool, explicit)
}

// Load treats a caller-supplied path like an explicit config flag.
func Load(path string) (*Config, error) {
	return LoadLocation(libconfig.Location{Path: path, Trusted: true})
}

func LoadLocation(loc libconfig.Location) (*Config, error) {
	path := loc.Path
	raw, err := libconfig.ReadFile(loc)
	if errors.Is(err, os.ErrNotExist) {
		return nil, liberrs.New(liberrs.Code(errs.CodeConfig),
			"no config at %s: set JMMMAIL_CONFIG or create the file", path).
			WithHint("run jmmail config init to create it")
	}
	if err != nil {
		return nil, errs.Config("read %s: %v", path, err)
	}
	cfg := &Config{}
	if err := toml.Unmarshal(raw, cfg); err != nil {
		return nil, errs.Config("parse %s: %v", path, err)
	}
	if len(cfg.Accounts) == 0 {
		return nil, errs.Config("%s has no [accounts.*] sections", path)
	}
	if err := cfg.Vault.validate(); err != nil {
		return nil, err
	}
	for name, account := range cfg.Accounts {
		account.Name = name
		account.applyDefaults()
		if err := account.validate(); err != nil {
			return nil, err
		}
	}
	return cfg, nil
}

// PlaintextPasswordWarning describes a config readable by group or others that
// also holds a plaintext password. Empty means there is nothing to report.
func (c *Config) PlaintextPasswordWarning(path string) string {
	if !c.hasPlaintextPassword() {
		return ""
	}
	info, err := os.Stat(path)
	// File info can be missing or meaningless (Windows ACLs, exotic mounts): stay quiet.
	if err != nil || info.Mode().Perm()&0o077 == 0 {
		return ""
	}
	return fmt.Sprintf("%s is group/world-readable and holds a plaintext password; "+
		"chmod 600 it and prefer the keychain", path)
}

func (c *Config) hasPlaintextPassword() bool {
	for _, account := range c.Accounts {
		if account.Password != "" {
			return true
		}
	}
	return false
}

// Account returns the named account, or the default one when name is empty.
func (c *Config) Account(name string) (*Account, error) {
	if name == "" {
		name = c.DefaultAccount
	}
	if name == "" {
		return nil, errs.Config("no account given and default_account is empty")
	}
	account, ok := c.Accounts[name]
	if !ok {
		return nil, errs.Config("unknown account %q", name)
	}
	return account, nil
}

func (a *Account) applyDefaults() {
	if a.Protocol == "" {
		a.Protocol = DefaultProtocol
	}
	if a.KeychainService == "" {
		a.KeychainService = DefaultKeychainService
	}
	if len(a.Folders) == 0 {
		a.Folders = []string{"Inbox", "Sent"}
	}
	if a.BodyDays == 0 {
		a.BodyDays = DefaultBodyDays
	}
	if a.SyncInterval == "" {
		a.SyncInterval = DefaultSyncInterval
	}
	if a.MaxCachedMIME == "" {
		a.MaxCachedMIME = DefaultMaxCachedMIME
	}
	if a.CacheBusyTimeout == "" {
		a.CacheBusyTimeout = DefaultBusyTimeout
	}
}

func (a *Account) validate() error {
	if a.Email == "" {
		return errs.Config("account %q: email is required", a.Name)
	}
	if err := a.validateSize(); err != nil {
		return err
	}
	switch a.Protocol {
	case "ews":
		return a.validateEWS()
	case "imap":
		return a.validateIMAP()
	default:
		return errs.Config("account %q: unknown protocol %q", a.Name, a.Protocol)
	}
}

func (a *Account) validateEWS() error {
	if a.EWS == nil || a.EWS.URL == "" {
		return errs.Config("account %q: ews.url is required (no default endpoint)", a.Name)
	}
	return nil
}

func (a *Account) validateIMAP() error {
	if a.IMAP == nil || a.IMAP.Host == "" {
		return errs.Config("account %q: imap.host is required", a.Name)
	}
	if a.IMAP.Port == 0 {
		a.IMAP.Port = DefaultIMAPPort
	}
	if a.IMAP.Username == "" {
		a.IMAP.Username = a.Email
	}
	if a.IMAP.TLS == "" {
		a.IMAP.TLS = "implicit"
	}
	return nil
}

// EnvPasswordName is the environment variable holding this account's secret.
func (a *Account) EnvPasswordName() string {
	return libconfig.EnvName(Tool, a.Name, "PASSWORD")
}

// LoginCandidates lists EWS logins to try in order, with no hardcoded domain.
func (a *Account) LoginCandidates() []string {
	if a.EWS == nil {
		return nil
	}
	local := a.Email
	if at := strings.Index(local, "@"); at > 0 {
		local = local[:at]
	}
	candidates := []string{a.Email, local}
	if a.EWS.Domain != "" {
		candidates = append(candidates, a.EWS.Domain+`\`+local)
	}
	return candidates
}

// Into turns the [vault] tables into the backends a reference may name. Only a
// trusted file declares one, so an untrusted config resolves no reference.
func (v VaultConfig) Into(trusted bool) map[string]ref.Backend {
	if !trusted {
		return nil
	}
	backends := map[string]ref.Backend{}
	if v.Address != "" {
		backends[ref.DefaultBackend] = ref.Backend{Name: ref.DefaultBackend, Address: v.Address,
			Namespace: v.Namespace, CAFile: v.CAFile, Version: versionOf(v.KV), Timeout: v.Timeout.or(ref.DefaultTimeout)}
	}
	for name, declared := range v.Backends {
		if declared.Address == "" {
			continue
		}
		backends[name] = ref.Backend{Name: name, Address: declared.Address,
			Namespace: declared.Namespace, CAFile: declared.CAFile, Version: versionOf(declared.KV),
			Timeout: declared.Timeout.or(ref.DefaultTimeout)}
	}
	return backends
}

// validate refuses an engine version the reader cannot honor.
func (v VaultConfig) validate() error {
	if err := validateKV("vault", v.KV); err != nil {
		return err
	}
	for name, backend := range v.Backends {
		if err := validateKV("vault.backends."+name, backend.KV); err != nil {
			return err
		}
	}
	return nil
}

func validateKV(key string, kv int) error {
	switch kv {
	case 0, 1, 2:
		return nil
	}
	return errs.Config("%s.kv must be 1 or 2, got %d", key, kv)
}

// versionOf defaults an absent kv: lib/ref reads the v1 path for any version
// other than 2, so an empty kv has to become 2 here.
func versionOf(kv int) int {
	if kv == 0 {
		return 2
	}
	return kv
}

func (d Duration) or(fallback time.Duration) time.Duration {
	if d.Duration <= 0 {
		return fallback
	}
	return d.Duration
}
