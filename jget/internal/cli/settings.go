package cli

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/site"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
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
	Refusal   string
	importErr error
	// Trusted preserves config-origin trust independently of the file permission gate.
	Trusted bool
}

// LoadSettings overlays the located project file, path, onto c and returns its
// instance entries. A file failing ownership or permission checks changes nothing.
func LoadSettings(c *Config, path string) ProjectSettings {
	if reason := settingsTrust(path); reason != "" {
		return ProjectSettings{Path: path, Refusal: reason}
	}
	raw, err := libconfig.ReadFile(libconfig.Location{Path: path})
	if errors.Is(err, libconfig.ErrImport) {
		return ProjectSettings{Path: path, Refusal: err.Error(), importErr: err}
	}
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
	raw, err := libconfig.ReadFile(libconfig.Location{Path: path})
	if err != nil {
		a.diag.Notice("warn", "ignoring %s: %v", path, err)
		return
	}
	var probe struct {
		GitHub    GitHubConfig    `toml:"github"`
		CodeHosts []CodeHostEntry `toml:"code_hosts"`
		Vault     map[string]any  `toml:"vault"`
	}
	if err := toml.Unmarshal(raw, &probe); err != nil {
		a.diag.Notice("warn", "ignoring %s: %v", path, err)
		return
	}
	if probe.Vault != nil {
		a.diag.Notice("warn", "ignoring %s: project config cannot declare vault backends", path)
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

// applyProject overlays the project file onto c atomically and returns its
// instance entries and its credential sections, leaving the user's in place.
func (c *Config) applyProject(raw []byte) (ProjectSettings, error) {
	var tables map[string]any
	if err := toml.Unmarshal(raw, &tables); err != nil {
		return ProjectSettings{}, err
	}
	if _, declared := tables["vault"]; declared {
		return ProjectSettings{}, fmt.Errorf("project config cannot declare vault backends")
	}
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
// optsFor names the trust of each group, because a project file that arrived with
// a clone may reference a source but never read one.
func instanceAuthFor(target *url.URL, project []InstanceEntry, projectTrusted bool,
	user []InstanceEntry, optsFor func(bool) ref.Options) (instanceAuth, bool, error) {
	key := originKey(target)
	for _, group := range []struct {
		entries []InstanceEntry
		trusted bool
	}{{project, projectTrusted}, {user, true}} {
		auth, ok, err := entryAuth(key, group.entries, optsFor(group.trusted))
		if err != nil {
			return instanceAuth{}, false, err
		}
		if ok {
			return auth, true, nil
		}
	}
	return instanceAuth{}, false, nil
}

// entryAuth returns the credential of the first entry for one origin key.
func entryAuth(key string, entries []InstanceEntry, o ref.Options) (instanceAuth, bool, error) {
	for _, entry := range entries {
		if entry.Token == "" || originOf(entry.URL) != key {
			continue
		}
		token, err := ref.Expand("instances.token", entry.Token, o)
		if err != nil {
			return instanceAuth{}, false, err
		}
		name := instanceLabel(entry, key)
		resolved := entry
		resolved.Token = token
		return instanceAuth{header: resolved.authorization(), name: name}, true, nil
	}
	return instanceAuth{}, false, nil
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
