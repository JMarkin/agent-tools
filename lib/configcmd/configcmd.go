// Package configcmd is the one `config` command surface the CLIs share: show,
// path, set, unset, edit, init and auth status behave the same in every tool, only
// each tool's key space differs.
package configcmd

import (
	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

// Adapter binds the shared commands to one tool's semantics.
type Adapter struct {
	Tool         config.Tool
	ExplicitPath func(*cobra.Command) string
	// Effective merges the loaded file with the tool's defaults and loader
	// overrides, returning entries with their origin.
	Effective func(config.Location) ([]Entry, error)
	// SecretKey reports whether a key path holds a credential and which
	// environment variable replaces it.
	SecretKey func(path string) (envName string, secret bool)
	// Credentials lists every credential the tool may need.
	Credentials func(config.Location) ([]secret.Credential, error)
	// Setup runs the tool's required-field wizard at the given destination.
	Setup func(cmd *cobra.Command, loc config.Location) error
}

// Entry is one flattened setting and where its effective value came from.
type Entry struct {
	Key    string
	Value  any
	Origin string // "file" | "default" | "env" | "flag"
	// Ref is the reference the file writes for this key, when it writes one. It
	// holds no secret: it names a source. A tool fills it while flattening, so a
	// report can show what a masked value actually reads.
	Ref string
}

// Add registers `config` with its show, path, set and unset actions. It prints
// nothing itself: payload goes to the root command's stdout, diagnostics to its
// stderr, and every error returns unchanged for the tool's own renderer.
func Add(root *cobra.Command, a Adapter) {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Show and change the configuration",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return show(cmd, a) },
	}
	// Persistent, so `config --global show` and `config show --global` agree.
	cmd.PersistentFlags().Bool("global", false, "use the user-level config file")
	cmd.PersistentFlags().Bool("local", false, "use the project-level config file")
	cmd.AddCommand(showCommand(a), pathCommand(a), setCommand(a), unsetCommand(a), editCommand(a))
	if a.Setup != nil {
		cmd.AddCommand(initCommand(a))
	}
	root.AddCommand(cmd)
	if a.Credentials != nil {
		root.AddCommand(authCommand(a))
	}
}

// destination resolves where an action reads or writes. LocateScope refuses
// conflicting flags before it touches the filesystem.
func destination(cmd *cobra.Command, a Adapter) (config.Location, error) {
	chosen, err := scope(cmd)
	if err != nil {
		return config.Location{}, err
	}
	explicit := ""
	if a.ExplicitPath != nil {
		explicit = a.ExplicitPath(cmd)
	}
	return config.LocateScope(a.Tool, explicit, chosen)
}

// scope combines the two destination flags. cobra merges the parent's persistent
// flags into every child, so one lookup serves all five commands.
func scope(cmd *cobra.Command) (config.Scope, error) {
	global, _ := cmd.Flags().GetBool("global")
	local, _ := cmd.Flags().GetBool("local")
	switch {
	case global && local:
		return config.ScopeDefault, errs.New(errs.Usage, "--global and --local cannot be combined")
	case global:
		return config.ScopeGlobal, nil
	case local:
		return config.ScopeLocal, nil
	}
	return config.ScopeDefault, nil
}
