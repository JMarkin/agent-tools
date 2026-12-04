package configcmd

import (
	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

func initCommand(a Adapter) *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Create a config by answering the required questions",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return runInit(cmd, a) },
	}
}

// runInit refuses an existing destination before the wizard opens a terminal, so a
// file the user already has stays as they left it.
func runInit(cmd *cobra.Command, a Adapter) error {
	loc, err := destination(cmd, a)
	if err != nil {
		return err
	}
	if !loc.Missing {
		return errs.New(errs.Config, "config %s already exists; it was left unchanged", loc.Path).
			WithHint("edit it with `%s config edit`", cmd.Root().Name())
	}
	return a.Setup(cmd, loc)
}
