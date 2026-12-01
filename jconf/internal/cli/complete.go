package cli

import (
	"sort"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
)

// noFiles stops the shell from offering paths where only our values fit.
const noFiles = cobra.ShellCompDirectiveNoFileComp

// completeFlag wires a flag's value completion; the flag must already exist.
func completeFlag(cmd *cobra.Command, name string, fn cobra.CompletionFunc) {
	_ = cmd.RegisterFlagCompletionFunc(name, fn)
}

// completeTargets offers target names from the config; it must stay offline and
// can never prompt, so it reads through Locate but never bootstraps.
func completeTargets(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	loc, err := config.Locate(optionsOf(cmd).config)
	if err != nil {
		return nil, noFiles
	}
	cfg, err := config.Load(loc.Path)
	if err != nil {
		return nil, noFiles
	}
	names := make([]string, 0, len(cfg.Targets))
	for name := range cfg.Targets {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, noFiles
}
