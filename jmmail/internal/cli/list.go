package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/format"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/cobrahelp"
)

// defaultLimit keeps a listing inside one screenful of agent context.
const defaultLimit = 20

type listFlags struct {
	folder string
	unread bool
	from   string
	since  string
	until  string
	limit  int
}

func newListCmd() *cobra.Command {
	flags := &listFlags{}
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List cached mail headers, newest first",
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := openApp(cmd, false)
			if err != nil {
				return err
			}
			defer a.close()
			ctx := cmd.Context()
			if err := a.ensureFresh(ctx); err != nil {
				return err
			}
			return a.list(ctx, flags)
		},
	}
	cmd.Flags().StringVar(&flags.folder, "folder", "", "folder path, e.g. Inbox/Reports")
	cobrahelp.CompleteFlag(cmd, "folder", completeFolders)
	cmd.Flags().BoolVar(&flags.unread, "unread", false, "only unread mail")
	cmd.Flags().StringVar(&flags.from, "from", "", "sender substring")
	cmd.Flags().StringVar(&flags.since, "since", "", "messages on or after this ISO date")
	cmd.Flags().StringVar(&flags.until, "until", "", "messages on or before this ISO date")
	cmd.Flags().IntVar(&flags.limit, "limit", defaultLimit, "maximum rows")
	addOutputFlags(cmd)
	cmd.AddCommand(newListFoldersCmd())
	return cmd
}

// newListFoldersCmd shows the server's folder names worth putting into the
// config.toml `folders` list; it needs the network, never the cache.
func newListFoldersCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "folders",
		Short: "List server folders available for the config.toml folders list",
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := openApp(cmd, true)
			if err != nil {
				return err
			}
			defer a.close()
			return a.listFolders(cmd.Context())
		},
	}
	addOutputFlags(cmd)
	return cmd
}

func (a *app) listFolders(ctx context.Context) error {
	folders, err := a.backend.Folders(ctx)
	if err != nil {
		return err
	}
	configured := map[string]bool{}
	for _, name := range a.account.Folders {
		configured[name] = true
	}
	if a.format != formatText {
		items := make([]map[string]any, 0, len(folders))
		for _, f := range folders {
			items = append(items, map[string]any{"name": f.Name, "configured": configured[f.Name]})
		}
		return a.printJSON(map[string]any{"count": len(items), "items": items})
	}
	for _, f := range folders {
		if configured[f.Name] {
			fmt.Fprintf(a.stdout, "%s  [configured]\n", f.Name)
		} else {
			fmt.Fprintln(a.stdout, f.Name)
		}
	}
	return nil
}

func (a *app) list(ctx context.Context, flags *listFlags) error {
	filter, err := listFilter(flags)
	if err != nil {
		return err
	}
	if err := a.requireStore(); err != nil {
		return err
	}
	rows, err := a.store.List(ctx, filter)
	if err != nil {
		return err
	}
	cut := flags.limit > 0 && len(rows) > flags.limit
	if cut {
		rows = rows[:flags.limit]
	}
	if err := a.renderRows(toRows(rows), toItems(rows)); err != nil {
		return err
	}
	if cut {
		a.note("rows %d (limit)", flags.limit)
	}
	return nil
}

func listFilter(flags *listFlags) (cache.ListFilter, error) {
	filter := cache.ListFilter{
		Folder:     flags.folder,
		UnreadOnly: flags.unread,
		From:       flags.from,
		Limit:      flags.limit + 1, // one extra row tells us the limit cut the set
	}
	since, err := parseDay(flags.since)
	if err != nil {
		return filter, err
	}
	until, err := parseDay(flags.until)
	if err != nil {
		return filter, err
	}
	filter.Since, filter.Until = since, until
	if flags.limit <= 0 {
		filter.Limit = 0
	}
	return filter, nil
}

// parseDay accepts the contract timestamp and a plain date.
func parseDay(raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}
	for _, layout := range []string{time.RFC3339, cache.DateLayout, "2006-01-02"} {
		if stamp, err := time.Parse(layout, raw); err == nil {
			return stamp, nil
		}
	}
	return time.Time{}, errs.Config("%q is not an ISO date", raw)
}

func toRows(messages []cache.Message) []format.Row {
	rows := make([]format.Row, 0, len(messages))
	for _, msg := range messages {
		rows = append(rows, row(msg))
	}
	return rows
}

func toItems(messages []cache.Message) []map[string]any {
	items := make([]map[string]any, 0, len(messages))
	for _, msg := range messages {
		items = append(items, fields(msg))
	}
	return items
}
