package cli

import (
	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
)

func newExplainCmd() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:   "explain <sql>",
		Short: "Show query execution plan in compact format",
		Args:  usageArgs(cobra.ArbitraryArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			statements, err := sqlSource(cmd, args, file)
			if err != nil {
				return err
			}
			return activeDriver(cmd, func(d driver.Driver) error {
				for _, statement := range statements {
					lines, err := d.Explain(statement)
					if err != nil {
						return err
					}
					if err := emitLines(cmd, lines); err != nil {
						return err
					}
				}
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "Read SQL from a file, - for stdin")
	return cmd
}
