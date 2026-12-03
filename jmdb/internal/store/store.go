// Package store keeps the saved connections in a connections.json file.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

const fileName = "connections.json"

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

// keychain reads one password from the OS keychain; tests swap the seam.
var keychain secret.Lookup = secret.Keychain

// explicit is this invocation's --config value; empty means discover.
var explicit string

// SetPath records --config before anything resolves the store.
func SetPath(path string) { explicit = path }

// Locate resolves the store file without reading it. Only an explicit path or one
// in the XDG or home directory is trusted to receive env and keychain passwords.
func Locate() (libconfig.Location, error) { return libconfig.Locate(Tool, explicit) }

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

// Conn is one saved connection as it appears in JSON.
type Conn struct {
	URL      string `json:"url"`
	Driver   string `json:"driver"`
	ReadOnly bool   `json:"readonly,omitempty"`
}

// Info is the resolved active connection.
type Info struct {
	Alias      string
	URL        string
	Driver     string
	ReadOnly   bool
	ConfigPath string
}

type contents struct {
	Connections map[string]Conn `json:"connections"`
	Active      *string         `json:"active"`
}

// Save stores a connection and makes it active.
func Save(alias, rawURL, drv string) error {
	return SaveReadOnly(alias, rawURL, drv, false)
}

// SaveReadOnly stores a connection with its protection and makes it active.
func SaveReadOnly(alias, rawURL, drv string, readOnly bool) error {
	data, err := load()
	if err != nil {
		return err
	}
	data.Connections[alias] = Conn{URL: rawURL, Driver: drv, ReadOnly: readOnly}
	data.Active = &alias
	return write(data)
}

// SetActive reports false when alias is unknown.
func SetActive(alias string) (bool, error) {
	data, err := load()
	if err != nil {
		return false, err
	}
	if _, ok := data.Connections[alias]; !ok {
		return false, nil
	}
	data.Active = &alias
	return true, write(data)
}

// Active resolves JMDB_URL first, then the stored active alias. A trusted store
// takes the alias password from the environment or the keychain.
func Active() (Info, bool, error) {
	if rawURL := os.Getenv("JMDB_URL"); rawURL != "" {
		return Info{Alias: "env", URL: rawURL, Driver: driver.Detect(rawURL)}, true, nil
	}
	location, err := Locate()
	if err != nil {
		return Info{}, false, err
	}
	data, err := load()
	if err != nil {
		return Info{}, false, err
	}
	info, ok := data.pick(data.Active)
	if !ok {
		return Info{}, false, nil
	}
	info.URL = withPassword(info.Alias, info.URL, location.Trusted)
	info.ConfigPath = location.Path
	return info, true, nil
}

// Lookup returns one saved connection with its password attached, so a command
// can open a connection that is not the active one.
func Lookup(alias string) (Conn, bool, error) {
	location, err := Locate()
	if err != nil {
		return Conn{}, false, err
	}
	data, err := load()
	if err != nil {
		return Conn{}, false, err
	}
	conn, ok := data.Connections[alias]
	if !ok {
		return Conn{}, false, nil
	}
	conn.URL = withPassword(alias, conn.URL, location.Trusted)
	return conn, true, nil
}

// List returns every saved connection without resolving passwords: completing an
// alias must not run a keychain query per candidate.
func List() (map[string]Conn, error) {
	data, err := load()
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

// withPassword attaches the password resolved from the environment or the
// keychain. A URL that carries its own password is the explicit source and wins.
func withPassword(alias, rawURL string, trusted bool) string {
	if !trusted {
		return rawURL
	}
	user, ok := passwordUser(rawURL)
	if !ok {
		return rawURL
	}
	password := secret.Resolve(PasswordEnv(alias), KeychainService, alias, "", keychain)
	if password == "" {
		return rawURL
	}
	return secret.WithPassword(withoutUser(rawURL), user, password)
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

func load() (*contents, error) {
	data := &contents{Connections: map[string]Conn{}}
	path := Path()
	raw, err := os.ReadFile(path) // #nosec G304 -- path comes from the user's flag, env or home.
	if errors.Is(err, os.ErrNotExist) {
		return data, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, data); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if data.Connections == nil {
		data.Connections = map[string]Conn{}
	}
	return data, nil
}

func write(data *contents) error {
	path := Path()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}
