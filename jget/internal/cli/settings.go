package cli

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/pelletier/go-toml/v2"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/site"
)

// The project settings layer: one file per working tree, found by walking up.
const (
	settingsDir  = ".jget"
	settingsFile = "settings.toml"
)

// ProjectSettings is what a run may take from .jget/settings.toml. Instance
// entries stay in their own list, so a project credential can never be mistaken
// for a user-configuration one.
type ProjectSettings struct {
	// Path is the settings file that was found, empty when there is none.
	Path string
	// Instances are the confluence entries of the project file, in file order.
	Instances []InstanceEntry
	// Refusal is why the file was ignored, empty when it was used.
	Refusal string
}

// LoadSettings discovers .jget/settings.toml from dir upward, overlays it onto c
// and returns the project instance entries. An untrusted file changes nothing.
func LoadSettings(c *Config, dir string) ProjectSettings {
	path := findSettings(dir)
	if path == "" {
		return ProjectSettings{}
	}
	if reason := settingsTrust(path); reason != "" {
		return ProjectSettings{Path: path, Refusal: reason}
	}
	raw, err := os.ReadFile(path) //nolint:gosec // the path is the discovered project settings file
	if err != nil {
		return ProjectSettings{Path: path, Refusal: fmt.Sprintf("ignoring %s: %v", path, err)}
	}
	instances, err := c.applyProject(raw)
	if err != nil {
		return ProjectSettings{Path: path, Refusal: fmt.Sprintf("ignoring %s: %v", path, err)}
	}
	return ProjectSettings{Path: path, Instances: instances}
}

// findSettings walks from dir to the filesystem root; the first file wins.
func findSettings(dir string) string {
	for {
		candidate := filepath.Join(dir, settingsDir, settingsFile)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// settingsTrust reports why a settings file may not be used, empty when it may.
func settingsTrust(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Sprintf("ignoring %s: %v", path, err)
	}
	return trustRefusal(path, info.Mode().Perm(), fileOwner(info), os.Getuid())
}

// trustRefusal names the first property that makes a settings file untrusted:
// another owner, or any group or other permission bit.
func trustRefusal(path string, mode os.FileMode, owner, uid int) string {
	if owner != uid {
		return fmt.Sprintf("ignoring %s: owned by uid %d, not by you (uid %d)", path, owner, uid)
	}
	if mode&0o077 != 0 {
		return fmt.Sprintf("ignoring %s: mode %04o is readable or writable by others, chmod 600 it", path, mode)
	}
	return ""
}

// fileOwner returns the uid that owns the file.
func fileOwner(info os.FileInfo) int {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return int(st.Uid)
	}
	return -1
}

// applyProject overlays the project file onto c atomically and returns its
// instance entries, leaving the user's list in place.
func (c *Config) applyProject(raw []byte) ([]InstanceEntry, error) {
	probe := *c
	// Detach the user's slice: the decoder writes into a slice it is given.
	probe.Confluence.Instances = nil
	if err := toml.Unmarshal(raw, &probe); err != nil {
		return nil, err
	}
	project := probe.Confluence.Instances
	probe.Confluence.Instances = c.Confluence.Instances
	*c = probe
	return project, nil
}

// instanceAuth is the credential one instance entry supplies and the label that
// names it in messages. header holds a secret and reaches only the request.
type instanceAuth struct {
	header string
	name   string
}

// instanceAuthFor builds the credential for the origin of target: project
// entries first, then user entries, and the first entry naming that origin wins.
func instanceAuthFor(target *url.URL, project, user []InstanceEntry) (instanceAuth, bool) {
	key := originKey(target)
	for _, group := range [][]InstanceEntry{project, user} {
		if auth, ok := entryAuth(key, group); ok {
			return auth, true
		}
	}
	return instanceAuth{}, false
}

// entryAuth returns the credential of the first entry for one origin key.
func entryAuth(key string, entries []InstanceEntry) (instanceAuth, bool) {
	for _, entry := range entries {
		if entry.Token == "" || originOf(entry.URL) != key {
			continue
		}
		name := instanceLabel(entry, key)
		return instanceAuth{header: entry.authorization(), name: name}, true
	}
	return instanceAuth{}, false
}

// entryName returns the label of the first entry naming one origin, whether or
// not it carries a token.
func entryName(key string, entries []InstanceEntry) (string, bool) {
	for _, entry := range entries {
		if originOf(entry.URL) == key {
			return instanceLabel(entry, key), true
		}
	}
	return "", false
}

// authorization builds the header value: a user name makes it Basic, a bare
// token Bearer.
func (e InstanceEntry) authorization() string {
	if e.User == "" {
		return "Bearer " + e.Token
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(e.User+":"+e.Token))
}

// duplicateOrigins names every origin that more than one entry speaks for,
// because a silent pick could send the wrong token.
func duplicateOrigins(project, user []InstanceEntry) []string {
	seen := make(map[string]bool, len(project)+len(user))
	reported := make(map[string]bool, len(project)+len(user))
	var warnings []string
	for _, group := range [][]InstanceEntry{project, user} {
		for _, entry := range group {
			key := originOf(entry.URL)
			if key == "" {
				continue
			}
			if !seen[key] {
				seen[key] = true
				continue
			}
			if reported[key] {
				continue
			}
			reported[key] = true
			warnings = append(warnings, fmt.Sprintf("instance %s is configured more than once, the first entry wins", key))
		}
	}
	return warnings
}

// originOf normalises an entry URL to scheme://host:port, or "" when unusable.
func originOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	return site.OriginKey(u)
}

// originKey is scheme://host:port with the scheme's default port made explicit,
// so https://host and https://host:443 name one instance.
func originKey(u *url.URL) string {
	return site.OriginKey(u)
}

// instanceLabel names an entry in a message: its label, else its origin.
func instanceLabel(entry InstanceEntry, origin string) string {
	if entry.Name != "" {
		return entry.Name
	}
	return origin
}
