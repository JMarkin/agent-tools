package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/sync"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/cobrahelp"
)

type syncFlags struct {
	resync bool
	since  string
	folder string
}

func newSyncCmd() *cobra.Command {
	flags := &syncFlags{}
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Sync the configured folders into the local cache",
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := openApp(cmd, true)
			if err != nil {
				return err
			}
			defer a.close()
			return a.syncCmd(cmd.Context(), flags)
		},
	}
	cmd.Flags().BoolVar(&flags.resync, "resync", false, "ignore the marker and rebuild the folder")
	cmd.Flags().StringVar(&flags.since, "since", "", "start the first pass at this ISO date")
	cmd.Flags().StringVar(&flags.folder, "folders", "", "comma separated folder subset")
	return cmd
}

// isTerminal reports whether f is an interactive terminal; progress output
// must stay off for agents and pipes.
func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func (a *app) syncCmd(ctx context.Context, flags *syncFlags) error {
	since, err := parseDay(flags.since)
	if err != nil {
		return err
	}
	opts := sync.Options{Full: flags.resync, Since: since, Folders: splitFolders(flags.folder)}
	if a.format == formatText && isTerminal(os.Stdout) {
		opts.Progress = func(folder string) { a.warning("sync: %s", folder) }
	}
	results, err := a.runSync(ctx, opts)
	if err != nil {
		if errs.Code(err) == errs.CodeUnreachable {
			a.warning("sync: skipped: unreachable %s", endpoint(a.account))
			return nil
		}
		return err
	}
	for _, result := range results {
		a.print(fmt.Sprintf("synced %s: +%d ~%d =%d\n",
			result.Folder, result.Added, result.Updated, result.Total))
	}
	a.warning("sync: done")
	return nil
}

func splitFolders(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// addOutputFlags adds the format switch to listing and read commands.
func addOutputFlags(cmd *cobra.Command) {
	cmd.Flags().StringP("format", "f", formatText, "output format: text|json|jsonl")
	cobrahelp.CompleteFlag(cmd, "format", cobra.FixedCompletions(
		[]string{formatText, formatJSON, formatJSONL}, cobrahelp.NoFileComp))
}
