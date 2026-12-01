package cli

import (
	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/confluence"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

// loadTarget resolves the config, bootstraps it when it is absent, and picks the
// target. It is the only place that can prompt.
func loadTarget(cmd *cobra.Command) (*config.Target, error) {
	loc, err := locateFor(cmd)
	if err != nil {
		return nil, err
	}
	if loc.Missing && !loc.Explicit && libconfig.Promptable() {
		if err := bootstrap(cmd, loc.Path); err != nil {
			return nil, err
		}
	}
	return pickTarget(cmd, loc)
}

// locateFor rejects an empty explicit path and resolves everything else.
func locateFor(cmd *cobra.Command) (config.Location, error) {
	opts := optionsOf(cmd)
	if cmd.Root().PersistentFlags().Changed("config") && opts.config == "" {
		return config.Location{}, errs.New(errs.Usage, "--config needs a path")
	}
	return config.Locate(opts.config)
}

// pickTarget loads the config, picks the target and resolves its token from the
// sources its location allows.
func pickTarget(cmd *cobra.Command, loc config.Location) (*config.Target, error) {
	cfg, err := config.Load(loc.Path)
	if err != nil {
		return nil, err
	}
	opts := optionsOf(cmd)
	target, err := cfg.Pick(opts.target)
	if err != nil {
		return nil, err
	}
	if err := target.ResolveToken(opts.token, loc.Trusted); err != nil {
		return nil, err
	}
	return target, nil
}

// newClient loads the config, picks the target and builds the REST client for it.
func newClient(cmd *cobra.Command) (*confluence.Client, error) {
	return newClientDry(cmd, false)
}

// newClientDry is newClient with the dry-run flag the write commands carry.
func newClientDry(cmd *cobra.Command, dry bool) (*confluence.Client, error) {
	opts := optionsOf(cmd)
	target, err := loadTarget(cmd)
	if err != nil {
		return nil, err
	}
	return confluence.New(target, confluence.Options{
		Timeout:   opts.timeout, // 0 unless the user set --timeout, so the target wins
		DryRun:    dry,
		UserAgent: "jconf/" + version,
	})
}
