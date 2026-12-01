package config

import (
	"errors"
	"os"
	"path/filepath"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// ProjectDir is the per-directory config folder searched before the home config.
const ProjectDir = ".jconf"

// ProjectFile is the config file name inside ProjectDir.
const ProjectFile = "config.toml"

// Location is where the config was resolved from.
type Location struct {
	Path     string // file Load reads; also where a new file is published
	Explicit bool   // named by --config or JCONF_CONFIG: never prompt, never create
	Missing  bool   // no candidate file exists on disk
}

// Locate resolves the config path without writing anything: the explicit source,
// else the project directory, else the XDG config directory. A missing file is
// not an error; an unreadable one is.
func Locate(explicit string) (Location, error) {
	if explicit != "" {
		found, err := usable(explicit)
		if err != nil {
			return Location{}, err
		}
		return Location{Path: explicit, Explicit: true, Missing: !found}, nil
	}
	// A deleted working directory must not read as "no config, let's create one".
	if _, err := os.Getwd(); err != nil {
		return Location{}, errs.Wrap(errs.Config, err, "resolve working directory")
	}
	project := filepath.Join(ProjectDir, ProjectFile)
	for _, candidate := range []string{project, xdgPath(), homePath()} {
		if candidate == "" {
			continue
		}
		found, err := usable(candidate)
		if err != nil {
			return Location{}, err
		}
		if found {
			return Location{Path: candidate}, nil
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
func xdgPath() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		return ""
	}
	return filepath.Join(base, "jconf", ProjectFile)
}

// homePath is the last-resort candidate under the home directory.
func homePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "jconf", ProjectFile)
}
