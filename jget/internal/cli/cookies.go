package cli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	cookiespkg "git.jmarkin.ru/jmarkin/agent-tools/jget/internal/cookies"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/session"
)

// cookiesCmd lists cookie names and domains, never values.
func (a *app) cookiesCmd() *cobra.Command {
	var host string
	cmd := &cobra.Command{
		Use:   "cookies [browser]",
		Short: "List cookie names and domains of a browser profile",
		Args:  upToOne,
		// A browser name is never a path.
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: a.run(func(cmd *cobra.Command, args []string) error {
			browser := a.cfg.Cookies
			if len(args) == 1 {
				browser = args[0]
			}
			return a.listBrowserCookies(cmd.Context(), browser, host)
		}),
	}
	cmd.Flags().StringVar(&host, "host", "", "only cookies for this domain")
	return cmd
}

// listBrowserCookies prints the name-only listing of one browser profile.
func (a *app) listBrowserCookies(ctx context.Context, browser, host string) error {
	source, err := cookiespkg.Load(ctx, cookiespkg.Options{
		Browser:        browser,
		AllHosts:       true,
		Timeout:        a.cfg.Timeout.Duration,
		FirefoxProfile: a.cfg.FirefoxProfile,
	})
	if err != nil {
		return err
	}
	rows := filterHost(source.Listing(), host)
	if a.cfg.Format == "json" || a.cfg.Format == "jsonl" {
		return a.writeJSON(rows)
	}
	var b strings.Builder
	b.WriteString("| Name | Domain | Expires |\n|---|---|---|\n")
	for _, row := range rows {
		fmt.Fprintf(&b, "| %s | %s | %s |\n", row.Name, row.Domain, expiryText(row.Expires))
	}
	if len(rows) == 0 {
		b.WriteString("| - | - | - |\n")
	}
	return a.writeString(b.String())
}

// filterHost narrows a listing to one domain.
func filterHost(rows []cookiespkg.Listed, host string) []cookiespkg.Listed {
	if host == "" {
		return rows
	}
	out := make([]cookiespkg.Listed, 0, len(rows))
	for _, row := range rows {
		if strings.Contains(row.Domain, host) {
			out = append(out, row)
		}
	}
	return out
}

// sessionCmd manages named encrypted jars.
func (a *app) sessionCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "session",
		Short: "Manage named encrypted cookie jars",
		Args:  noArgs,
		RunE:  a.run(func(c *cobra.Command, _ []string) error { return c.Help() }),
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "list",
			Short: "List stored sessions",
			Args:  noArgs,
			RunE: a.run(func(*cobra.Command, []string) error {
				names, err := a.sessionStore().List()
				if err != nil {
					return err
				}
				if a.cfg.Format == "json" || a.cfg.Format == "jsonl" {
					return a.writeJSON(names)
				}
				if len(names) == 0 {
					return a.writeString("no sessions\n")
				}
				return a.writeString(strings.Join(names, "\n") + "\n")
			}),
		},
		&cobra.Command{
			Use:               "show <name>",
			Short:             "Show cookie names, domains and expiry of one session",
			Args:              exactlyOne("session show"),
			ValidArgsFunction: cobra.NoFileCompletions,
			RunE: a.run(func(_ *cobra.Command, args []string) error {
				return a.showSession(args[0])
			}),
		},
		&cobra.Command{
			Use:               "rm <name>",
			Short:             "Remove one session",
			Args:              exactlyOne("session rm"),
			ValidArgsFunction: cobra.NoFileCompletions,
			RunE: a.run(func(_ *cobra.Command, args []string) error {
				if err := a.sessionStore().Remove(args[0]); err != nil {
					return err
				}
				return a.writeString("removed session " + args[0] + "\n")
			}),
		},
	)
	return cmd
}

// showSession prints a jar without its values.
func (a *app) showSession(name string) error {
	stored, err := a.sessionStore().Load(name)
	if err != nil {
		return err
	}
	rows := make([]cookiespkg.Listed, 0, len(stored))
	for _, c := range stored {
		rows = append(rows, cookiespkg.Listed{Name: c.Name, Domain: c.Domain, Expires: c.Expires})
	}
	if a.cfg.Format == "json" || a.cfg.Format == "jsonl" {
		return a.writeJSON(rows)
	}
	var b strings.Builder
	b.WriteString("| Name | Domain | Expires |\n|---|---|---|\n")
	for _, row := range rows {
		fmt.Fprintf(&b, "| %s | %s | %s |\n", row.Name, row.Domain, expiryText(row.Expires))
	}
	return a.writeString(b.String())
}

// sessionStore returns the configured jar store.
func (a *app) sessionStore() *session.Store { return session.New(a.cfg.StateDir) }

// expiryText renders an optional expiry.
func expiryText(at *time.Time) string {
	if at == nil {
		return "-"
	}
	return at.UTC().Format(time.RFC3339)
}
