package cli

import (
	"sort"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/cobrahelp"
)

// completeTargets offers target names from the config; it must stay offline and
// can never prompt, so it reads through Locate but never bootstraps.
func completeTargets(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	loc, err := config.Locate(optionsOf(cmd).config)
	if err != nil {
		return nil, cobrahelp.NoFileComp
	}
	cfg, err := config.LoadLocation(loc)
	if err != nil {
		return nil, cobrahelp.NoFileComp
	}
	names := make([]string, 0, len(cfg.Targets))
	for name := range cfg.Targets {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, cobrahelp.NoFileComp
}
