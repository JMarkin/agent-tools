// Package store keeps the saved connections in .jmdb/connections.json.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
)

const fileName = "connections.json"

// Conn is one saved connection as it appears in JSON.
type Conn struct {
	URL    string `json:"url"`
	Driver string `json:"driver"`
}

// Info is the resolved active connection.
type Info struct {
	Alias  string
	URL    string
	Driver string
}

type contents struct {
	Connections map[string]Conn `json:"connections"`
	Active      *string         `json:"active"`
}

// Path returns the store path: cwd/.jmdb if it exists, else ~/.jmdb if it
// exists, else cwd/.jmdb so new projects stay local.
func Path() string {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	local := filepath.Join(cwd, ".jmdb")
	if exists(local) {
		return filepath.Join(local, fileName)
	}
	if home, err := os.UserHomeDir(); err == nil {
		global := filepath.Join(home, ".jmdb")
		if exists(global) {
			return filepath.Join(global, fileName)
		}
	}
	return filepath.Join(local, fileName)
}

// Save stores a connection and makes it active.
func Save(alias, url, drv string) error {
	data, err := load()
	if err != nil {
		return err
	}
	data.Connections[alias] = Conn{URL: url, Driver: drv}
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

// Active resolves JMDB_URL first, then the stored active alias.
func Active() (Info, bool, error) {
	if url := os.Getenv("JMDB_URL"); url != "" {
		return Info{Alias: "env", URL: url, Driver: driver.Detect(url)}, true, nil
	}
	data, err := load()
	if err != nil {
		return Info{}, false, err
	}
	if data.Active == nil {
		return Info{}, false, nil
	}
	conn, ok := data.Connections[*data.Active]
	if !ok {
		return Info{}, false, nil
	}
	return Info{Alias: *data.Active, URL: conn.URL, Driver: conn.Driver}, true, nil
}

// List returns every saved connection.
func List() (map[string]Conn, error) {
	data, err := load()
	if err != nil {
		return nil, err
	}
	return data.Connections, nil
}

func load() (*contents, error) {
	data := &contents{Connections: map[string]Conn{}}
	raw, err := os.ReadFile(Path())
	if errors.Is(err, os.ErrNotExist) {
		return data, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, data); err != nil {
		return nil, fmt.Errorf("parse %s: %w", Path(), err)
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

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
