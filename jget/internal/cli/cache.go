package cli

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/archive"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// cacheCmd groups the read-only archive commands.
func (a *app) cacheCmd() *cobra.Command {
	cache := &cobra.Command{
		Use:   "cache",
		Short: "Inspect and prune the archive",
		Args:  noArgs,
		RunE:  a.run(func(cmd *cobra.Command, _ []string) error { return cmd.Help() }),
	}
	cache.AddCommand(a.cacheStatsCmd(), a.cacheListCmd(), a.cacheShowCmd(), a.cacheForgetCmd())
	return cache
}

// cacheStatsCmd reports the size of the archive.
func (a *app) cacheStatsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stats",
		Short: "Report entry count, version count, bytes and time range",
		Args:  noArgs,
		RunE: a.run(func(*cobra.Command, []string) error {
			stats, err := a.archive().Stats()
			if err != nil {
				return err
			}
			oldest, newest := unixTime(stats.Oldest), unixTime(stats.Newest)
			if a.cfg.Format == "json" || a.cfg.Format == "jsonl" {
				payload := map[string]any{
					"entries": stats.Entries, "versions": stats.Versions, "bytes": stats.Bytes,
					"oldest": oldest, "newest": newest,
				}
				return a.writeJSON(payload)
			}
			var b strings.Builder
			b.WriteString("| Entries | Versions | Bytes | Oldest | Newest |\n")
			b.WriteString("|---|---|---|---|---|\n")
			fmt.Fprintf(&b, "| %d | %d | %d | %s | %s |\n", stats.Entries, stats.Versions, stats.Bytes, oldest, newest)
			return a.writeString(b.String())
		}),
	}
}

// cacheListCmd lists one line per entry.
func (a *app) cacheListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List stored entries",
		Args:  noArgs,
		RunE: a.run(func(*cobra.Command, []string) error {
			type row struct {
				URL      string `json:"url"`
				Versions int    `json:"versions"`
				Bytes    int64  `json:"bytes"`
				Last     string `json:"last_fetch"`
			}
			rows := make([]row, 0, 16)
			err := a.archive().Walk(func(entry archive.Entry, versions []archive.Version) error {
				newest := archive.Newest(versions)
				rows = append(rows, row{
					URL:      entry.URL,
					Versions: len(versions),
					Bytes:    archive.EntrySize(entry),
					Last:     newest.Meta.FetchedAt.UTC().Format(time.RFC3339),
				})
				return nil
			})
			if err != nil {
				return err
			}
			if a.cfg.Format == "json" || a.cfg.Format == "jsonl" {
				return a.writeJSON(rows)
			}
			var b strings.Builder
			for _, r := range rows {
				fmt.Fprintf(&b, "%s\t%d\t%d\t%s\n", r.URL, r.Versions, r.Bytes, r.Last)
			}
			return a.writeString(b.String())
		}),
	}
}

// cacheShowCmd lists the versions of every entry of one URL.
func (a *app) cacheShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "show <url>",
		Short:             "Show the versions of every stored entry of one URL",
		Args:              exactlyOne("cache show"),
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			versions, err := a.versionsOf(args[0])
			if err != nil {
				return err
			}
			if len(versions) == 0 {
				return errs.New(errs.CacheMiss, "nothing stored for %s", args[0])
			}
			if a.cfg.Format == "json" || a.cfg.Format == "jsonl" {
				return a.writeJSON(versions)
			}
			var b strings.Builder
			b.WriteString("| Version | Mode | Status | Classification | Tokens | Fetched | Validated | Credentials |\n")
			b.WriteString("|---|---|---|---|---|---|---|---|\n")
			for _, v := range versions {
				fmt.Fprintf(&b, "| %s | %s | %d | %s | %d | %s | %s | %s |\n", v.Name, v.Meta.ResolvedMode,
					v.Meta.Status, v.Meta.Classification, v.Meta.Tokens,
					v.Meta.FetchedAt.UTC().Format(time.RFC3339), v.Meta.ValidatedAt.UTC().Format(time.RFC3339),
					v.Meta.Credentials)
			}
			return a.writeString(b.String())
		}),
	}
}

// versionsOf collects the versions of every entry of one URL, whatever
// credential fingerprint it was stored under. Newest last.
func (a *app) versionsOf(rawURL string) ([]archive.Version, error) {
	target, err := archive.NormalizeURL(rawURL)
	if err != nil {
		return nil, err
	}
	versions := make([]archive.Version, 0, 4)
	err = a.archive().Walk(func(entry archive.Entry, found []archive.Version) error {
		if entry.URL == target {
			versions = append(versions, found...)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(versions, func(i, j int) bool {
		a, b := versions[i].Meta.FetchedAt, versions[j].Meta.FetchedAt
		if !a.Equal(b) {
			return a.Before(b)
		}
		return versions[i].Name < versions[j].Name
	})
	return versions, nil
}

// cacheForgetCmd is the only deletion path.
func (a *app) cacheForgetCmd() *cobra.Command {
	var (
		all bool
		yes bool
	)
	cmd := &cobra.Command{
		Use:               "forget <url>|--all",
		Short:             "Remove stored entries",
		Args:              upToOne,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			return a.forget(args, all, yes)
		}),
	}
	cmd.Flags().BoolVar(&all, "all", false, "remove every entry")
	cmd.Flags().BoolVar(&yes, "yes", false, "confirm removal of more than one entry")
	return cmd
}

// forget removes entries after the confirmation rule.
func (a *app) forget(args []string, all, yes bool) error {
	store := a.archive()
	if !all && len(args) != 1 {
		return errs.New(errs.Usage, "cache forget needs a URL or --all")
	}
	count, err := a.forgetCount(args, all)
	if err != nil {
		return err
	}
	if count > 1 && !yes {
		return errs.New(errs.Usage, "refusing to remove %d entries without --yes", count).
			WithHint("add --yes to confirm")
	}
	var removed []string
	if all {
		removed, err = store.ForgetAll()
	} else {
		removed, err = store.Forget(args[0])
	}
	if err != nil {
		return err
	}
	if a.cfg.Format == "json" || a.cfg.Format == "jsonl" {
		return a.writeJSON(map[string]any{"removed": removed, "entries": len(removed)})
	}
	return a.writeString(fmt.Sprintf("removed %d entries\n", len(removed)))
}

// forgetCount counts the entries a forget would remove.
func (a *app) forgetCount(args []string, all bool) (int, error) {
	if all {
		stats, err := a.archive().Stats()
		if err != nil {
			return 0, err
		}
		return stats.Entries, nil
	}
	target, err := archive.NormalizeURL(args[0])
	if err != nil {
		return 0, err
	}
	count := 0
	err = a.archive().Walk(func(entry archive.Entry, _ []archive.Version) error {
		if entry.URL == target {
			count++
		}
		return nil
	})
	return count, err
}

// archive returns the configured archive.
func (a *app) archive() *archive.Archive { return archive.New(a.cfg.ArchiveDir) }

// writeJSON renders a value in the configured machine format.
func (a *app) writeJSON(value any) error {
	switch a.cfg.Format {
	case "jsonl":
		encoded, err := json.Marshal(value)
		if err != nil {
			return errs.Wrap(errs.Failure, err, "encode output")
		}
		return a.writeString(string(encoded) + "\n")
	default:
		encoded, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			return errs.Wrap(errs.Failure, err, "encode output")
		}
		return a.writeString(string(encoded) + "\n")
	}
}

// writeString writes a payload to stdout.
func (a *app) writeString(payload string) error {
	if _, err := a.out.Write([]byte(payload)); err != nil {
		return errs.Wrap(errs.Failure, err, "write output")
	}
	return nil
}

// unixTime renders a millisecond timestamp, or a dash when unset.
func unixTime(ms int64) string {
	if ms == 0 {
		return "-"
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

// upToOne accepts zero or one positional argument.
func upToOne(_ *cobra.Command, args []string) error {
	if len(args) > 1 {
		return errs.New(errs.Usage, "at most one URL, got %d", len(args))
	}
	return nil
}
