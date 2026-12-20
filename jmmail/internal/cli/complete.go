package cli

import (
	"sort"
	"time"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/cobrahelp"
)

// completeAccounts offers the account names from the config file.
func completeAccounts(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	cfg, err := loadForCompletion(cmd)
	if err != nil {
		return nil, cobrahelp.NoFileComp
	}
	names := make([]string, 0, len(cfg.Accounts))
	for name := range cfg.Accounts {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, cobrahelp.NoFileComp
}

// loadForCompletion reads the config Tab completion needs, honoring --config.
func loadForCompletion(cmd *cobra.Command) (*config.Config, error) {
	location, err := locate(cmd)
	if err != nil {
		return nil, err
	}
	return config.LoadLocation(location)
}

// completeFolders offers the folders already cached for the account; it must
// stay offline, so a missing, locked or unknown cache completes nothing.
func completeFolders(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	accountName, _ := cmd.Flags().GetString("account")
	cfg, err := loadForCompletion(cmd)
	if err != nil {
		return nil, cobrahelp.NoFileComp
	}
	acc, err := cfg.Account(accountName)
	if err != nil {
		return nil, cobrahelp.NoFileComp
	}
	// Capped: a Tab keypress must not wait for a running sync to finish.
	store, err := cache.Open(cache.DefaultPath(acc.Name), min(acc.BusyTimeout(), 100*time.Millisecond))
	if err != nil {
		return nil, cobrahelp.NoFileComp
	}
	defer func() { _ = store.Close() }()
	folders, err := store.Folders(cmd.Context())
	if err != nil {
		return nil, cobrahelp.NoFileComp
	}
	names := make([]string, 0, len(folders))
	for _, folder := range folders {
		names = append(names, folder.Name)
	}
	return names, cobrahelp.NoFileComp
}
