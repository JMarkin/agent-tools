package config

import libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"

// ProjectDir is the per-directory config folder searched before the home config.
const ProjectDir = ".jconf"

// ProjectFile is the config file name inside ProjectDir.
const ProjectFile = "config.toml"

// Tool names the directories, the file and the environment variable jconf searches.
var Tool = libconfig.Tool{Project: ProjectDir, Dir: "jconf", File: ProjectFile, Env: EnvPath}

// Location is where the config was resolved from; Trusted reports whether a token
// may also come from the environment or the keychain.
type Location = libconfig.Location

// Locate resolves the config path without writing anything: the explicit source,
// else the project directory, else the XDG config directory, then home. A missing
// file is not an error; an unreadable one is.
func Locate(explicit string) (Location, error) { return libconfig.Locate(Tool, explicit) }
