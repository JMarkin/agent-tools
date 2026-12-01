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

// usable reports whether path is an existing regular file.
func usable(path string) (bool, error) {
	info, err := os.Stat(path)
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
	var b []byte
	for _, r := range prefix {
		switch {
		case r >= 'a' && r <= 'z':
			b = append(b, byte(r-'a'+'A'))
		case (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			b = append(b, byte(r))
		default:
			b = append(b, '_')
		}
	}
	b = append(b, '_')
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z':
			b = append(b, byte(r-'a'+'A'))
		case (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			b = append(b, byte(r))
		default:
			b = append(b, '_')
		}
	}
	b = append(b, '_')
	for _, r := range kind {
		if r >= 'a' && r <= 'z' {
			r -= 'a' - 'A'
		}
		b = append(b, byte(r))
	}
	return string(b)
}
