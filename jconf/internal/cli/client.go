package cli

import (
	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/confluence"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
)

// loadTarget resolves the config and picks the target. A missing file is a
// diagnostic naming `config init`, never a prompt.
func loadTarget(cmd *cobra.Command) (*config.Target, error) {
	loc, err := locateFor(cmd)
	if err != nil {
		return nil, err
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
	target, err := configuredTarget(cmd, loc)
	if err != nil {
		return nil, err
	}
	return authorizedTarget(cmd, loc, target)
}

func configuredTarget(cmd *cobra.Command, loc config.Location) (*config.Target, error) {
	loggerOf(cmd).Debugf("config: %s", loc.Path)
	cfg, err := config.LoadLocation(loc)
	if err != nil {
		return nil, err
	}
	return cfg.Pick(optionsOf(cmd).target)
}

func authorizedTarget(cmd *cobra.Command, loc config.Location, target *config.Target) (*config.Target, error) {
	opts := optionsOf(cmd)
	log := loggerOf(cmd)
	log.Infof("credential resolution started")
	log.Debugf("credential policy: trusted=%t explicit=%t", loc.Trusted, opts.token != "")
	if opts.token == "" {
		if source, err := ref.SourceOf(target.Token); err == nil {
			log.Debugf("credential reference source=%s", source)
		}
	}
	err := target.ResolveToken(opts.token, loc.Trusted)
	if err != nil {
		log.Infof("credential resolution failed")
		return nil, err
	}
	log.Infof("credential resolution succeeded")
	loggerOf(cmd).Infof("target %s (%s)", target.Name, liblog.URLTarget(target.URL))
	return target, nil
}

// newClient loads the config, picks the target and builds the REST client for it.
func newClient(cmd *cobra.Command) (*confluence.Client, error) {
	return newClientDry(cmd, false)
}

// newClientDry is newClient with the dry-run flag the write commands carry.
func newClientDry(cmd *cobra.Command, dry bool) (*confluence.Client, error) {
	target, err := loadTarget(cmd)
	if err != nil {
		return nil, err
	}
	return clientFor(cmd, target, dry)
}

func clientFor(cmd *cobra.Command, target *config.Target, dry bool) (*confluence.Client, error) {
	opts := optionsOf(cmd)
	return confluence.New(target, confluence.Options{
		Timeout:   opts.timeout, // 0 unless the user set --timeout, so the target wins
		DryRun:    dry,
		UserAgent: "jconf/" + version,
		Log:       loggerOf(cmd),
	})
}
