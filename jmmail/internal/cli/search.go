package cli

import (
	"context"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/cobrahelp"
)

type searchFlags struct {
	field  string
	folder string
	limit  int
}

func newSearchCmd() *cobra.Command {
	flags := &searchFlags{}
	cmd := &cobra.Command{
		Use:   "search QUERY",
		Short: "Full-text search over cached subject, sender and body",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := openApp(cmd, false)
			if err != nil {
				return err
			}
			defer a.close()
			ctx := cmd.Context()
			if err := a.ensureFresh(ctx); err != nil {
				return err
			}
			return a.search(ctx, strings.Join(args, " "), flags)
		},
	}
	cmd.Flags().StringVar(&flags.field, "field", "any", "search in any|subject|sender|body")
	cobrahelp.CompleteFlag(cmd, "field", cobra.FixedCompletions(
		[]string{"any", "subject", "sender", "body"}, cobrahelp.NoFileComp))
	cmd.Flags().StringVar(&flags.folder, "folder", "", "restrict to one folder")
	cobrahelp.CompleteFlag(cmd, "folder", completeFolders)
	cmd.Flags().IntVar(&flags.limit, "limit", defaultLimit, "maximum rows")
	addOutputFlags(cmd)
	return cmd
}

func (a *app) search(ctx context.Context, query string, flags *searchFlags) error {
	if strings.TrimSpace(query) == "" {
		return errs.Config("search needs a query")
	}
	limit := flags.limit
	if limit <= 0 {
		limit = 0
	}
	if err := a.requireStore(); err != nil {
		return err
	}
	rows, err := a.store.Search(ctx, cache.SearchFilter{
		Query: query, Field: flags.field, Folder: flags.folder, Limit: searchLimit(limit),
	})
	if err != nil {
		return errs.Config("%v", err)
	}
	cut := limit > 0 && len(rows) > limit
	if cut {
		rows = rows[:limit]
	}
	uncached := uncachedBodies(rows)
	if err := a.renderRows(toRows(rows), toItems(rows)); err != nil {
		return err
	}
	a.searchNotes(cut, limit, uncached)
	return nil
}

// searchLimit asks for one extra row so the caller knows the limit cut the set.
func searchLimit(limit int) int {
	if limit <= 0 {
		return 0
	}
	return limit + 1
}

func uncachedBodies(rows []cache.Message) int {
	count := 0
	for _, msg := range rows {
		if msg.BodyText == "" {
			count++
		}
	}
	return count
}

// searchNotes reports a cut listing and matches whose body is not cached.
func (a *app) searchNotes(cut bool, limit, uncached int) {
	if cut {
		a.note("rows %d (limit)", limit)
	}
	if uncached > 0 {
		a.note("body not cached for %d matches", uncached)
	}
}
