package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"
)

func newFoldersCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "folders",
		Short: "List cached folders with unread and total counters",
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := openApp(cmd, false)
			if err != nil {
				return err
			}
			defer a.close()
			return a.folders(cmd.Context())
		},
	}
	addOutputFlags(cmd)
	return cmd
}

func (a *app) folders(ctx context.Context) error {
	if err := a.requireStore(); err != nil {
		return err
	}
	states, err := a.store.Folders(ctx)
	if err != nil {
		return err
	}
	if a.format != formatText {
		items := make([]map[string]any, 0, len(states))
		for _, state := range states {
			items = append(items, map[string]any{
				"folder": state.Name, "unread": state.Unread, "total": state.Total,
			})
		}
		return a.printJSON(map[string]any{"count": len(items), "items": items})
	}
	for _, state := range states {
		a.print(fmt.Sprintf("%s %d/%d\n", state.Name, state.Unread, state.Total))
	}
	return nil
}
