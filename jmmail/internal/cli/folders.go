package cli

import (
	"context"
	"fmt"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
	"github.com/spf13/cobra"
)

func newFoldersCmd() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "folders",
		Short: "List cached folders with unread and total counters",
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := openApp(cmd, all)
			if err != nil {
				return err
			}
			defer a.close()
			return a.folders(cmd.Context(), all)
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "include server folders that were never synced (needs the network)")
	addOutputFlags(cmd)
	return cmd
}

func (a *app) folders(ctx context.Context, all bool) error {
	if err := a.requireStore(); err != nil {
		return err
	}
	states, err := a.store.Folders(ctx)
	if err != nil {
		return err
	}
	if all {
		states, err = a.mergeServerFolders(ctx, states)
		if err != nil {
			return err
		}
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

// mergeServerFolders replaces the cached list with every folder the server
// knows; counters come from the cache, folders never synced show 0/0, and
// cached folders the server no longer has keep their counters at the end.
func (a *app) mergeServerFolders(ctx context.Context, states []cache.FolderState) ([]cache.FolderState, error) {
	server, err := a.backend.Folders(ctx)
	if err != nil {
		return nil, err
	}
	cached := make(map[string]cache.FolderState, len(states))
	for _, state := range states {
		cached[state.Name] = state
	}
	merged := make([]cache.FolderState, 0, len(server))
	for _, folder := range server {
		if state, ok := cached[folder.Name]; ok {
			merged = append(merged, state)
			delete(cached, folder.Name)
			continue
		}
		merged = append(merged, cache.FolderState{Name: folder.Name})
	}
	for _, state := range states {
		if _, ok := cached[state.Name]; ok {
			merged = append(merged, state)
		}
	}
	return merged, nil
}
