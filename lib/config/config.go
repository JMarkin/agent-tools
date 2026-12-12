// Package config resolves and writes a tool's config file the same way in every
// CLI: explicit source, project directory, XDG, home. It never guesses a schema.
package config

import (
	"errors"
	"os"
	"path/filepath"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// Tool names the directories and variable one CLI uses.
type Tool struct {
	Project string // project directory searched first, e.g. ".jconf"
	Dir     string // XDG and home subdirectory, e.g. "jconf"
	File    string // file name inside that directory
	Env     string // path override, e.g. "JCONF_CONFIG"
	// Prefix is the environment stem for per-entry secrets; it defaults to Dir.
	// jmmail keeps its historical JMMMAIL prefix even though its directory is jmmail.
	Prefix string
	// Legacy is an extra home-relative directory searched after ~/.config.
	Legacy string
}

// Location is where the config resolved to.
type Location struct {
	Path     string // file Load reads; also where a new file is published
	Explicit bool   // named by the flag or the environment: never prompt, never create
	Missing  bool   // no candidate exists on disk
	// Trusted reports whether secrets from the environment or the keychain may be
	// attached to this file. A config discovered in the project directory is not
	// trusted: it can arrive with a cloned repository and send a token elsewhere.
	Trusted bool
}

// Locate resolves the config path without writing anything. A missing file is not
// an error; an unreadable one is. An explicit path never falls through to a
// lower candidate.
func Locate(t Tool, explicit string) (Location, error) {
	if explicit == "" {
		explicit = os.Getenv(t.Env)
	}
	if explicit != "" {
		found, err := usable(explicit)
		return Location{Path: explicit, Explicit: true, Missing: !found, Trusted: true}, err
	}
	// A deleted working directory must not read as "no config, let's create one".
	if _, err := os.Getwd(); err != nil {
		return Location{}, errs.Wrap(errs.Config, err, "resolve working directory")
	}
	project := filepath.Join(t.Project, t.File)
	if found, err := usable(project); err != nil {
		return Location{}, err
	} else if found {
		return Location{Path: project, Trusted: false}, nil
	}
	for _, candidate := range []string{xdgPath(t), homePath(t), legacyPath(t)} {
		if candidate == "" {
			continue
		}
		found, err := usable(candidate)
		if err != nil {
			return Location{}, err
		}
		if found {
			return Location{Path: candidate, Trusted: true}, nil
		}
	}
	return Location{Path: project, Missing: true}, nil
}

// Scope selects a write destination.
type Scope uint8

const (
	ScopeDefault Scope = iota // whatever the tool reads today
	ScopeGlobal               // user-level config directory
	ScopeLocal                // ./<Tool.Project>/<Tool.File>
)

// LocateScope resolves a write destination without writing anything. The default
// scope keeps Locate as the only owner of search precedence, so a write lands
// where the tool reads. Conflicting choices are a usage error before any
// filesystem access.
func LocateScope(t Tool, explicit string, scope Scope) (Location, error) {
	if err := checkScope(t, explicit, scope); err != nil {
		return Location{}, err
	}
	switch scope {
	case ScopeLocal:
		return scoped(filepath.Join(t.Project, t.File), false)
	case ScopeGlobal:
		return scoped(userPath(t), true)
	case ScopeDefault:
		loc, err := Locate(t, explicit)
		if err != nil || !loc.Missing || loc.Explicit {
			return loc, err
		}
		// Nothing exists yet, so create at the user level rather than in a project
		// directory that a clone can bring along.
		return scoped(userPath(t), true)
	}
	return Location{}, errs.New(errs.Usage, "unknown config scope %d", scope)
}

// checkScope refuses an ambiguous selection before anything touches the disk.
func checkScope(t Tool, explicit string, scope Scope) error {
	if scope > ScopeLocal {
		// Scopes are not a bitmask, so global|local can only arrive here.
		return errs.New(errs.Usage, "--global and --local cannot be combined")
	}
	if scope == ScopeDefault {
		return nil
	}
	if explicit != "" {
		return errs.New(errs.Usage, "--config and a scope flag cannot be combined")
	}
	if os.Getenv(t.Env) != "" {
		return errs.New(errs.Usage, "$%s and a scope flag cannot be combined", t.Env)
	}
	return nil
}

// scoped is a Location for a destination the caller forced.
func scoped(path string, trusted bool) (Location, error) {
	if path == "" {
		return Location{}, errs.New(errs.Config, "no user config directory: HOME is unset")
	}
	found, err := usable(path)
	if err != nil {
		return Location{}, err
	}
	return Location{Path: path, Missing: !found, Trusted: trusted}, nil
}

// UserDir is the tool's user-level config directory: $XDG_CONFIG_HOME/<Dir>, else
// ~/.config/<Dir>. It errors when neither variable names a directory.
func UserDir(t Tool) (string, error) {
	if path := xdgPath(t); path != "" {
		return filepath.Dir(path), nil
	}
	if path := homePath(t); path != "" {
		return filepath.Dir(path), nil
	}
	return "", errs.New(errs.Config, "no user config directory: HOME is unset")
}

// userPath is the user-level destination: XDG when set, else ~/.config.
func userPath(t Tool) string {
	if path := xdgPath(t); path != "" {
		return path
	}
	return homePath(t)
}

// usable reports whether path is an existing regular file.
func usable(path string) (bool, error) {
	info, err := os.Stat(path) //nolint:gosec // Explicit config paths are supported.
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, errs.Wrap(errs.Config, err, "stat config %s", path)
	}
	if !info.Mode().IsRegular() {
		return false, errs.New(errs.Config, "config %s is not a regular file", path)
	}
	return true, nil
}

// xdgPath is the XDG candidate, empty when the variable is unset.
func xdgPath(t Tool) string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		return ""
	}
	return filepath.Join(base, t.Dir, t.File)
}

// homePath is the candidate under ~/.config.
func homePath(t Tool) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", t.Dir, t.File)
}

// legacyPath is the pre-XDG home candidate some tools still read.
func legacyPath(t Tool) string {
	if t.Legacy == "" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, t.Legacy, t.File)
}

// EnvName builds the secret variable for one named entry: "<PREFIX>_<NAME>_<KIND>",
// upper case, with anything outside [A-Z0-9] folded to "_".
func EnvName(t Tool, name, kind string) string {
	prefix := t.Prefix
	if prefix == "" {
		prefix = t.Dir
	}
	b := appendName(nil, prefix)
	b = append(b, '_')
	b = appendName(b, name)
	b = append(b, '_')
	for _, r := range kind {
		if r >= 'a' && r <= 'z' {
			r -= 'a' - 'A'
		}
		b = append(b, byte(r&255))
	}
	return string(b)
}

func appendName(b []byte, part string) []byte {
	for _, r := range part {
		switch {
		case r >= 'a' && r <= 'z':
			b = append(b, byte(r-'a'+'A'))
		case (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			b = append(b, byte(r&255))
		default:
			b = append(b, '_')
		}
	}
	return b
}
