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

// ProjectSettings is what a run took from the project settings file. Instance
// entries stay in their own list, so a project credential can never be mistaken
// for a user-configuration one.
type ProjectSettings struct {
	// Path is the settings file that was found, empty when there is none.
	Path string
	// Instances are the confluence entries of the project file, in file order.
	Instances []InstanceEntry
	// GitHub is the project file's [github] section, kept out of the user config
	// so a project token cannot stand in for a user one.
	GitHub GitHubConfig
	// CodeHosts are the project file's [[code_hosts]] entries, kept apart for the
	// same reason.
	CodeHosts []CodeHostEntry
	// Refusal is why the file was ignored, empty when it was used.
	Refusal string
}

// LoadSettings overlays the located project file, path, onto c and returns its
// instance entries. An untrusted file changes nothing.
func LoadSettings(c *Config, path string) ProjectSettings {
	if reason := settingsTrust(path); reason != "" {
		return ProjectSettings{Path: path, Refusal: reason}
	}
	raw, err := os.ReadFile(path) //nolint:gosec // the path is the discovered project settings file
	if err != nil {
		return ProjectSettings{Path: path, Refusal: fmt.Sprintf("ignoring %s: %v", path, err)}
	}
	project, err := c.applyProject(raw)
	if err != nil {
		return ProjectSettings{Path: path, Refusal: fmt.Sprintf("ignoring %s: %v", path, err)}
	}
	project.Path = path
	return project
}

// LoadProjectCredentials reads the credential sections of a project settings
// file when the run resolved its config elsewhere. The trust gate and the
// overlay order of every other setting stay unchanged.
func (a *app) LoadProjectCredentials() {
	if a.project.Path != "" {
		return // the located config already is the project file
	}
	path := filepath.Join(Tool.Project, Tool.File)
	if _, err := os.Stat(path); err != nil {
		return
	}
	if reason := settingsTrust(path); reason != "" {
		a.diag.Notice("warn", "%s", reason)
		return
	}
	raw, err := os.ReadFile(path) //nolint:gosec // the trust gate ran above
	if err != nil {
		a.diag.Notice("warn", "ignoring %s: %v", path, err)
		return
	}
	var probe struct {
		GitHub    GitHubConfig    `toml:"github"`
		CodeHosts []CodeHostEntry `toml:"code_hosts"`
	}
	if err := toml.Unmarshal(raw, &probe); err != nil {
		a.diag.Notice("warn", "ignoring %s: %v", path, err)
		return
	}
	a.project.Path, a.project.GitHub, a.project.CodeHosts = path, probe.GitHub, probe.CodeHosts
}

// printableConfig renders the resolved configuration with the project file's
// code hosts, which stay out of the user config so their tokens stay apart.
func (a *app) printableConfig() (string, error) {
	cfg := a.cfg
	cfg.CodeHosts = append(append([]CodeHostEntry(nil), a.project.CodeHosts...), a.cfg.CodeHosts...)
	return cfg.Render()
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
// instance entries and its credential sections, leaving the user's in place.
func (c *Config) applyProject(raw []byte) (ProjectSettings, error) {
	probe := *c
	// Detach the user's slices and sections: the decoder writes into what it is given.
	probe.Confluence.Instances = nil
	probe.GitHub = GitHubConfig{}
	probe.CodeHosts = nil
	if err := toml.Unmarshal(raw, &probe); err != nil {
		return ProjectSettings{}, err
	}
	project := ProjectSettings{Instances: probe.Confluence.Instances, GitHub: probe.GitHub, CodeHosts: probe.CodeHosts}
	probe.Confluence.Instances = c.Confluence.Instances
	probe.GitHub = c.GitHub
	probe.CodeHosts = c.CodeHosts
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
