// Package store keeps the saved connections in a config.toml file.
package store

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

const fileName = "config.toml"

// legacyFile is the name this version refuses to read; the constant is the only place
// the old name survives.
const legacyFile = "connections.json"

// ErrLegacyStore marks a previous-format store this version refuses to read.
var ErrLegacyStore = errors.New("previous-format store")

// EnvPath overrides the store location.
const EnvPath = "JMDB_CONFIG"

// KeychainService holds one password per alias.
const KeychainService = "jmdb"

// Tool puts jmdb on the shared search order: --config, JMDB_CONFIG, ./.jmdb,
// the XDG config directory, then the legacy ~/.jmdb.
var Tool = libconfig.Tool{
	Project: ".jmdb",
	Dir:     "jmdb",
	File:    fileName,
	Env:     EnvPath,
	Prefix:  "JMDB",
	Legacy:  ".jmdb",
}

// keychain reads one password from the keyring chain; tests swap the seam.
var keychain secret.Lookup = secret.Chain

// explicit is this invocation's --config value; empty means discover.
var explicit string

// SetPath records --config before anything resolves the store.
func SetPath(path string) { explicit = path }

// Locate resolves the store file without reading it. Only an explicit path or one
// in the XDG or home directory is trusted to receive env and keychain passwords.
// A store left in the previous format is a refusal, never a silent empty store.
func Locate() (libconfig.Location, error) {
	location, err := libconfig.Locate(Tool, explicit)
	if err != nil {
		return location, err
	}
	return location, legacyProbe(location)
}

// legacyProbe reports a previous-format store that would otherwise read as "no
// connections": an explicit path is refused by name only, and discovery is probed only
// when no new-format store resolved, so a working store wins over a leftover file.
func legacyProbe(location libconfig.Location) error {
	if location.Explicit {
		if !location.Missing && filepath.Base(location.Path) == legacyFile {
			return legacyRefusal(location.Path)
		}
		return nil
	}
	if !location.Missing {
		return nil
	}
	probe := Tool
	probe.File = legacyFile
	probe.Env = "" // --config must not leak in as the probe's explicit path
	older, err := libconfig.Locate(probe, "")
	if err != nil || older.Missing {
		return err
	}
	return legacyRefusal(older.Path)
}

// legacyRefusal names the file and the conversion. Moving it aside comes first because
// the refusal blocks the very command that re-adds an alias.
func legacyRefusal(path string) error {
	return fmt.Errorf(`%w %s; move it aside, then re-add each alias with "jmdb connect <url> --as <alias>" `+
		`(add --readonly to keep a read-only entry), then delete it`, ErrLegacyStore, path)
}

// Path returns the store path: the first candidate that exists, else the project
// one so a new checkout stays local.
func Path() string {
	location, err := Locate()
	if err != nil {
		return filepath.Join(Tool.Project, Tool.File)
	}
	return location.Path
}

// PasswordEnv is the variable holding alias's password for a trusted config.
func PasswordEnv(alias string) string { return libconfig.EnvName(Tool, alias, "PASSWORD") }

// Conn is one saved connection as it appears in the TOML document.
type Conn struct {
	URL      string `toml:"url"`
	Driver   string `toml:"driver"`
	ReadOnly bool   `toml:"readonly,omitempty"`
}

// Info is the resolved active connection.
type Info struct {
	Alias      string
	URL        string
	Driver     string
	ReadOnly   bool
	ConfigPath string
	// KeyringLocked reports a vault that refused the password read, so the
	// diagnostic can name the unlock the user performs outside this tool.
	KeyringLocked bool
}

type contents struct {
	Connections map[string]Conn `toml:"connections"`
	Active      *string         `toml:"active"`
	// Vault names the secret store a reference may read. Decoding it here is free;
	// only backends() validates it, so shell completion cannot fail on it.
	Vault VaultConfig `toml:"vault,omitempty"`
}

// VaultConfig is the [vault] table. It holds an address and never a token: the
// token arrives through the credential chain like any other.
type VaultConfig struct {
	Address   string                  `toml:"address,omitempty"`
	Namespace string                  `toml:"namespace,omitempty"`
	CAFile    string                  `toml:"ca_file,omitempty"`
	KV        int                     `toml:"kv,omitempty"`
	Timeout   string                  `toml:"timeout,omitempty"`
	Token     string                  `toml:"token,omitempty"`
	Backends  map[string]VaultBackend `toml:"backends,omitempty"`
}

// VaultBackend is one named [vault.backends.<name>] table.
type VaultBackend struct {
	Address   string `toml:"address,omitempty"`
	Namespace string `toml:"namespace,omitempty"`
	CAFile    string `toml:"ca_file,omitempty"`
	KV        int    `toml:"kv,omitempty"`
	Timeout   string `toml:"timeout,omitempty"`
	Token     string `toml:"token,omitempty"`
}

// Save stores a connection and makes it active.
func Save(alias, rawURL, drv string) error {
	return SaveReadOnly(alias, rawURL, drv, false)
}

// SaveReadOnly stores a connection with its protection and makes it active.
func SaveReadOnly(alias, rawURL, drv string, readOnly bool) error {
	_, location, err := load()
	if err != nil {
		return err
	}
	return write(location.Path, alias, &Conn{URL: rawURL, Driver: drv, ReadOnly: readOnly})
}

// SetActive reports false when alias is unknown.
func SetActive(alias string) (bool, error) {
	data, location, err := load()
	if err != nil {
		return false, err
	}
	if _, ok := data.Connections[alias]; !ok {
		return false, nil
	}
	return true, write(location.Path, alias, nil)
}

// Active resolves JMDB_URL first, then the stored active alias. A trusted store
// takes the alias password from the keyring or the environment.
func Active() (Info, bool, error) {
	if rawURL := os.Getenv("JMDB_URL"); rawURL != "" {
		return Info{Alias: "env", URL: rawURL, Driver: driver.Detect(rawURL)}, true, nil
	}
	data, location, err := load()
	if err != nil {
		return Info{}, false, err
	}
	info, ok := data.pick(data.Active)
	if !ok {
		return Info{}, false, nil
	}
	info.URL, info.KeyringLocked, err = withPassword(info.Alias, info.URL, data, location.Trusted)
	if err != nil {
		return Info{}, false, err
	}
	info.ConfigPath = location.Path
	return info, true, nil
}

// Lookup returns one saved connection with its password attached, so a command
// can open a connection that is not the active one.
func Lookup(alias string) (Conn, bool, error) {
	data, location, err := load()
	if err != nil {
		return Conn{}, false, err
	}
	conn, ok := data.Connections[alias]
	if !ok {
		return Conn{}, false, nil
	}
	conn.URL, _, err = withPassword(alias, conn.URL, data, location.Trusted)
	if err != nil {
		return Conn{}, false, err
	}
	return conn, true, nil
}

// List returns every saved connection without resolving passwords: completing an
// alias must not run a keychain query per candidate.
func List() (map[string]Conn, error) {
	data, _, err := load()
	if err != nil {
		return nil, err
	}
	return data.Connections, nil
}

// pick turns the active alias into Info; an empty or unknown alias is no connection.
func (c *contents) pick(alias *string) (Info, bool) {
	if alias == nil {
		return Info{}, false
	}
	conn, ok := c.Connections[*alias]
	if !ok {
		return Info{}, false
	}
	return Info{Alias: *alias, URL: conn.URL, Driver: conn.Driver, ReadOnly: conn.ReadOnly}, true
}

// withPassword expands a source reference in the URL, then attaches the password
// resolved from the keyring or the environment. A URL that carries its own
// password is the explicit source and wins. The second result reports a locked
// vault, which the caller names instead of unlocking it.
func withPassword(alias, rawURL string, data *contents, trusted bool) (resolved string, locked bool, err error) {
	key := "connections." + alias + ".url"
	expanded, err := ref.Expand(key, rawURL, ref.Options{
		Trusted: trusted, Keyring: keychain, Vaults: data.Vault.into(), Token: data.Vault.token,
	})
	if err != nil {
		return "", false, err
	}
	rawURL = expanded
	if !trusted {
		return rawURL, false, nil
	}
	user, ok := passwordUser(rawURL)
	if !ok {
		return rawURL, false, nil
	}
	password, resolveErr := secret.Resolve(PasswordEnv(alias), KeychainService, alias, "", keychain)
	if password == "" {
		return rawURL, errors.Is(resolveErr, secret.ErrLocked), nil
	}
	return secret.WithPassword(withoutUser(rawURL), user, password), false, nil
}

// URLCredential reports the password a saved URL carries itself, and whether the
// URL names a user that still needs one from the environment or the keychain.
func URLCredential(rawURL string) (password string, needs bool) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.User == nil {
		return "", false
	}
	password, has := parsed.User.Password()
	return password, !has
}

// passwordUser reports the user of a URL that carries no password of its own.
func passwordUser(rawURL string) (string, bool) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.User == nil {
		return "", false
	}
	if _, has := parsed.User.Password(); has {
		return "", false
	}
	return parsed.User.Username(), true
}

// withoutUser drops the whole userinfo, which secret.WithPassword puts back.
func withoutUser(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	parsed.User = nil
	return parsed.String()
}

// Redact keeps a URL's password out of stdout as ***; the user and host stay, so
// the connection is still recognizable.
func Redact(rawURL string) string { return driver.Redact(rawURL) }

// WithoutPassword drops the password, so a URL can live in a file a commit would
// publish: *** stored there would be a password no server accepts.
func WithoutPassword(rawURL string) string { return driver.WithoutPassword(rawURL) }

func load() (*contents, libconfig.Location, error) {
	location, err := Locate()
	if err != nil {
		return nil, location, err
	}
	data := &contents{Connections: map[string]Conn{}}
	raw, err := libconfig.ReadFile(location)
	if location.Missing && errors.Is(err, os.ErrNotExist) {
		return data, location, nil
	}
	if err == nil {
		err = toml.Unmarshal(raw, data)
	}
	if err != nil {
		return nil, location, fmt.Errorf("parse %s: %w", location.Path, err)
	}
	return data, location, nil
}

func write(path, alias string, conn *Conn) error {
	// Never copy imported aliases or vault settings into the root document.
	doc, err := libconfig.ReadDocument(path)
	if err != nil {
		return err
	}
	doc["active"] = alias
	if conn != nil {
		setConnection(doc, alias, conn)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	raw, err := toml.Marshal(doc)
	if err != nil {
		return err
	}
	// The ignore entry goes first: a store the operator cannot find is worse than a file that
	// outlived a failed write.
	if dir == Tool.Project {
		if _, err := ensureIgnoreEntry(dir, libconfig.TempNameShape(path)); err != nil {
			return err
		}
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return err
	}
	return nil
}

func setConnection(doc map[string]any, alias string, conn *Conn) {
	connections, _ := doc["connections"].(map[string]any)
	if connections == nil {
		connections = map[string]any{}
		doc["connections"] = connections
	}
	if _, imports := doc["import"]; !imports {
		connections[alias] = conn
		return
	}
	table, _ := connections[alias].(map[string]any)
	if table == nil {
		table = map[string]any{}
		connections[alias] = table
	}
	table["url"] = conn.URL
	table["driver"] = conn.Driver
	// An omitted false would inherit readonly = true from an import.
	table["readonly"] = conn.ReadOnly
}

// ensureIgnoreEntry keeps a project store and its temp names out of git: a converted
// checkout can arrive with an ignore file that lists only the old name. It reports whether
// this call created the file, so a failed write can remove what it made.
func ensureIgnoreEntry(dir, glob string) (bool, error) {
	created, err := libconfig.EnsureIgnoreFile(dir, glob)
	if err != nil || created {
		return created, err
	}
	path := filepath.Join(dir, ".gitignore")
	raw, err := os.ReadFile(path) // #nosec G304 -- dir is the store's own directory.
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == glob {
			return false, nil
		}
	}
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		raw = append(raw, '\n')
	}
	// #nosec G703 -- the ignore file sits beside the store, whose directory we already own.
	return false, os.WriteFile(path, append(raw, glob+"\n"...), 0o600)
}

// token resolves the vault token through the credential chain: the environment,
// the keyring, then the file. A flag would persist it in shell history, so there
// is none. VAULT_ADDR and VAULT_NAMESPACE stay unread: the address comes from
// config only, so a stray variable cannot redirect a credential.
func (v VaultConfig) token() (string, error) {
	return secret.Resolve("VAULT_TOKEN", "vault", "token", v.Token, keychain)
}

// into turns the [vault] tables into the backends a reference may name. The
// trust gate lives in ref.Expand, so an untrusted store resolves nothing here too.
func (v VaultConfig) into() map[string]ref.Backend {
	defaults := ref.Backend{Name: "default", Address: v.Address, Namespace: v.Namespace, CAFile: v.CAFile,
		Version: v.KV, Timeout: durationOf(v.Timeout)}
	if defaults.Address == "" {
		defaults = ref.Backend{}
	}
	backends := map[string]ref.Backend{}
	if defaults.Address != "" {
		backends[ref.DefaultBackend] = defaults
	}
	for name, declared := range v.Backends {
		backend := ref.Backend{Name: name, Address: declared.Address, Namespace: declared.Namespace, CAFile: declared.CAFile,
			Version: declared.KV, Timeout: durationOf(declared.Timeout)}
		if backend.Address == "" {
			continue
		}
		backends[name] = backend
	}
	return backends
}

// durationOf parses one timeout, falling back to the package default.
func durationOf(raw string) time.Duration {
	if raw == "" {
		return 0
	}
	parsed, err := time.ParseDuration(raw)
	if err != nil || parsed <= 0 {
		return 0
	}
	return parsed
}
