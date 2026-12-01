package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
)

func newSnapCmd() *cobra.Command {
	var limit int
	cmd := &cobra.Command{
		Use:   "snap",
		Short: "Unread counts, latest mail and upcoming events in one call",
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
			return a.snap(ctx, limit)
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 10, "latest messages to include")
	return cmd
}

func (a *app) snap(ctx context.Context, limit int) error {
	if err := a.requireStore(); err != nil {
		return err
	}
	states, err := a.store.Folders(ctx)
	if err != nil {
		return err
	}
	a.print("unread: " + unreadLine(states) + "\n")
	messages, err := a.store.List(ctx, cache.ListFilter{Limit: limit})
	if err != nil {
		return err
	}
	a.print("--- latest\n")
	for _, msg := range messages {
		a.print(fmt.Sprintf("%s %s [%s] %s %s\n", msg.ShortID, msg.Date.Format(cache.DateLayout),
			readMark(msg.IsRead), msg.Sender, msg.Subject))
	}
	return a.snapEvents(ctx)
}

func unreadLine(states []cache.FolderState) string {
	line := ""
	for i, state := range states {
		if i > 0 {
			line += ", "
		}
		line += fmt.Sprintf("%s %d", state.Name, state.Unread)
	}
	return line
}

func readMark(isRead bool) string {
	if isRead {
		return "r"
	}
	return "u"
}

// snapEvents is best effort: an IMAP account or a dead server just skips it.
func (a *app) snapEvents(ctx context.Context) error {
	backend, err := a.requireBackend()
	if err != nil {
		return nil
	}
	live, ok := backend.(liveBackend)
	if !ok {
		return nil
	}
	events, err := live.Calendar(ctx, time.Now(), time.Now().AddDate(0, 0, 7))
	if err != nil || len(events) == 0 {
		return nil
	}
	a.print("--- events\n")
	for _, event := range events {
		a.print(fmt.Sprintf("%s %s\n", event.Start.UTC().Format(time.RFC3339), event.Subject))
	}
	return nil
}
