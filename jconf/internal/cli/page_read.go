package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/confluence"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/output"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/pageref"
)

// newPageChildrenCmd lists the direct children of one page.
func newPageChildrenCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "children <ref|--space K --title T>",
		Short: "list the direct children of a page",
		Args:  usageArgs(cobra.MaximumNArgs(1)),
		RunE:  runPageChildren,
	}
	refFlags(cmd)
	limitFlags(cmd)
	bodyFormatFlag(cmd)
	cmd.Flags().Bool("content", false, "include each child's body")
	return cmd
}

// runPageChildren lists one page's children, optionally with their bodies.
func runPageChildren(cmd *cobra.Command, args []string) error {
	page, client, err := resolvePage(cmd, args)
	if err != nil {
		return err
	}
	limit, all := paging(cmd)
	slice, err := client.Children(cmd.Context(), page.ID, limit, all)
	if err != nil {
		return err
	}
	noteMore(cmd, slice)
	withContent, _ := cmd.Flags().GetBool("content")
	if withContent {
		if err := loadBodies(cmd, client, slice.Items); err != nil {
			return err
		}
	}
	return emitRows(cmd, childRows(slice.Items, page.ID), optionsOf(cmd))
}

// childRows marks every child one level below parent; a child listing carries no ancestors, so
// the parent it was asked for fills the gap.
func childRows(items []confluence.Page, parent string) []pageRow {
	rows := make([]pageRow, len(items))
	for i, page := range items {
		if page.Parent == "" {
			page.Parent = parent
		}
		rows[i] = pageRow{page: page, depth: 1}
	}
	return rows
}

// loadBodies fetches each listed page and stores its converted body for --content.
func loadBodies(cmd *cobra.Command, client *confluence.Client, items []confluence.Page) error {
	format := bodyFormatOf(cmd)
	for i := range items {
		full, err := incidentalPage(cmd, client, pageref.Ref{PageID: items[i].ID})
		if err != nil {
			return err
		}
		body, err := renderBody(cmd, full.Body, format)
		if err != nil {
			return err
		}
		items[i].Markdown = body
	}
	return nil
}

// newPageTreeCmd lists one space's pages with their root ancestor.
func newPageTreeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tree --space KEY",
		Short: "list a space's pages with parent, depth and version",
		Args:  usageArgs(cobra.NoArgs),
		RunE:  runPageTree,
	}
	cmd.Flags().String("space", "", "space key to list")
	limitFlags(cmd)
	return cmd
}

// runPageTree prints one line per page of the space.
func runPageTree(cmd *cobra.Command, _ []string) error {
	space, _ := cmd.Flags().GetString("space")
	if strings.TrimSpace(space) == "" {
		return errs.New(errs.Usage, "no space given").WithHint("pass --space with the space key")
	}
	client, err := newClient(cmd)
	if err != nil {
		return err
	}
	limit, all := paging(cmd)
	slice, err := client.Tree(cmd.Context(), space, limit, all)
	if err != nil {
		return err
	}
	noteMore(cmd, slice)
	return emitRows(cmd, treeRows(slice.Items), optionsOf(cmd))
}

// treeRows reports each page's depth from its parent link alone.
// shortcut: a space listing keeps only the root ancestor, so depth is 0 or 1, upgrade when
// Page carries the whole chain.
func treeRows(items []confluence.Page) []pageRow {
	rows := make([]pageRow, len(items))
	for i, page := range items {
		depth := 0
		if page.Parent != "" {
			depth = 1
		}
		rows[i] = pageRow{page: page, depth: depth}
	}
	return rows
}

// newPageHistoryCmd reads one stored version, or the current metadata by default.
func newPageHistoryCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "history <ref|--space K --title T>",
		Short: "read one version's metadata and body",
		Args:  usageArgs(cobra.MaximumNArgs(1)),
		RunE:  runPageHistory,
	}
	refFlags(cmd)
	bodyFormatFlag(cmd)
	cmd.Flags().Int("version", 0, "version to read; default: the current one")
	return cmd
}

// runPageHistory reports the version read alongside the current one.
func runPageHistory(cmd *cobra.Command, args []string) error {
	page, client, err := resolvePage(cmd, args)
	if err != nil {
		return err
	}
	opts := optionsOf(cmd)
	version, _ := cmd.Flags().GetInt("version")
	if version == 0 {
		return emit(cmd, output.Payload{Text: metadataText(page), Fields: pageFields(page, "")}, opts)
	}
	stored, err := client.History(cmd.Context(), page.ID, version)
	if err != nil {
		return err
	}
	body, err := renderBody(cmd, stored.Body, bodyFormatOf(cmd))
	if err != nil {
		return err
	}
	fields := pageFields(stored, body)
	fields["current_version"] = page.Version
	return emit(cmd, output.Payload{Text: versionText(stored, page.Version, body), Fields: fields}, opts)
}

// versionText is the `history --version N` shape: the version read and the current number.
func versionText(stored *confluence.Page, current int, body string) string {
	text := fmt.Sprintf("id=%s version=%d updated=%s title=%q\nurl=%s\ncurrent=%d\n",
		stored.ID, stored.Version, stamp(stored.Updated), stored.Title, stored.URL, current)
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return text + body
}

// newPageDiffCmd prints a unified diff between two versions.
func newPageDiffCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "diff <ref|--space K --title T> --from N --to N",
		Short: "diff two versions of a page",
		Args:  usageArgs(cobra.MaximumNArgs(1)),
		RunE:  runPageDiff,
	}
	refFlags(cmd)
	cmd.Flags().Int("from", 0, "older version to compare")
	cmd.Flags().Int("to", 0, "newer version to compare")
	return cmd
}

// runPageDiff prints the patch between --from and --to.
func runPageDiff(cmd *cobra.Command, args []string) error {
	page, client, err := resolvePage(cmd, args)
	if err != nil {
		return err
	}
	from, to, err := versionPair(cmd)
	if err != nil {
		return err
	}
	text, err := client.Diff(cmd.Context(), page.ID, from, to)
	if err != nil {
		return err
	}
	fields := map[string]any{"id": page.ID, "from": from, "to": to, "diff": text}
	return emit(cmd, output.Payload{Text: text, Fields: fields}, optionsOf(cmd))
}

// versionPair validates the two version flags; a diff needs both.
func versionPair(cmd *cobra.Command) (from, to int, err error) {
	from, _ = cmd.Flags().GetInt("from")
	to, _ = cmd.Flags().GetInt("to")
	if from <= 0 || to <= 0 {
		return 0, 0, errs.New(errs.Usage, "pass --from and --to with version numbers")
	}
	return from, to, nil
}

// newPageRestrictionsCmd groups the restriction commands.
func newPageRestrictionsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "restrictions",
		Short: "read or set page restrictions",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := cmd.Help(); err != nil {
				return err
			}
			return errs.New(errs.Usage, "no restrictions subcommand")
		},
	}
	cmd.AddCommand(newRestrictionsGetCmd(), newRestrictionsSetCmd())
	return cmd
}

// newRestrictionsGetCmd prints who may read and update a page.
func newRestrictionsGetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get <ref|--space K --title T>",
		Short: "read a page's read and update restrictions",
		Args:  usageArgs(cobra.MaximumNArgs(1)),
		RunE:  runRestrictionsGet,
	}
	refFlags(cmd)
	return cmd
}

// runRestrictionsGet reports both operations.
func runRestrictionsGet(cmd *cobra.Command, args []string) error {
	page, client, err := resolvePage(cmd, args)
	if err != nil {
		return err
	}
	restrictions, err := client.Restrictions(cmd.Context(), page.ID)
	if err != nil {
		return err
	}
	return emit(cmd, restrictionsPayload(restrictions), optionsOf(cmd))
}

// newRestrictionsSetCmd replaces both restriction operations of one page.
func newRestrictionsSetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set <ref|--space K --title T>",
		Short: "replace a page's read and update restrictions",
		Long: "Replace both operations. The flags are the complete new state: a flag left out " +
			"REMOVES the restrictions of its operation, and no flag at all removes every " +
			"restriction, making the page readable and editable as before. Comma-separate names.",
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: runRestrictionsSet,
	}
	refFlags(cmd)
	cmd.Flags().String("read-users", "", "comma-separated users allowed to read; omit to remove")
	cmd.Flags().String("read-groups", "", "comma-separated groups allowed to read; omit to remove")
	cmd.Flags().String("edit-users", "", "comma-separated users allowed to update; omit to remove")
	cmd.Flags().String("edit-groups", "", "comma-separated groups allowed to update; omit to remove")
	dryRunFlag(cmd)
	return cmd
}

// runRestrictionsSet replaces both operations and reports what the server stored.
func runRestrictionsSet(cmd *cobra.Command, args []string) error {
	ref, err := referenceOf(cmd, args)
	if err != nil {
		return err
	}
	requested := confluence.Restrictions{
		Read:   confluence.RestrictionSet{Users: nameList(cmd, "read-users"), Groups: nameList(cmd, "read-groups")},
		Update: confluence.RestrictionSet{Users: nameList(cmd, "edit-users"), Groups: nameList(cmd, "edit-groups")},
	}
	page, client, err := resolveWrite(cmd, ref)
	if err != nil {
		return err
	}
	if client.DryRunEnabled() {
		return restrictionsDry(cmd, client, page.ID, requested)
	}
	stored, err := client.SetRestrictions(cmd.Context(), page.ID, requested)
	if err != nil {
		return err
	}
	return emit(cmd, restrictionsPayload(stored), optionsOf(cmd))
}

// restrictionsDry prints both PUTs: one DryRun cannot carry more than one operation.
func restrictionsDry(cmd *cobra.Command, client *confluence.Client, id string, requested confluence.Restrictions) error {
	opts := optionsOf(cmd)
	read, err := client.SetRestrictionsDry(cmd.Context(), id, requested)
	if err != nil {
		return err
	}
	if err := emitDryRun(cmd, read, opts); err != nil {
		return err
	}
	body, err := restrictionJSON(requested.Update)
	if err != nil {
		return err
	}
	update := &confluence.DryRun{
		Method: http.MethodPut,
		Path:   strings.TrimSuffix(read.Path, "/read") + "/update",
		Body:   body,
	}
	return emitDryRun(cmd, update, opts)
}

// restrictionJSON encodes one operation's PUT body.
// shortcut: the wire shape is copied from the client, upgrade when it can preview both PUTs.
func restrictionJSON(set confluence.RestrictionSet) ([]byte, error) {
	names := func(list []string) []map[string]string {
		out := make([]map[string]string, 0, len(list))
		for _, name := range list {
			out = append(out, map[string]string{"name": name})
		}
		return out
	}
	raw, err := json.Marshal(map[string]any{"user": names(set.Users), "group": names(set.Groups)})
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "encode restrictions")
	}
	return raw, nil
}

// nameList splits a comma-separated flag value; an omitted flag yields no names.
func nameList(cmd *cobra.Command, name string) []string {
	value, _ := cmd.Flags().GetString(name)
	names := make([]string, 0, 2)
	for _, part := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			names = append(names, trimmed)
		}
	}
	return names
}

// restrictionsPayload is the one shape both restriction commands print.
func restrictionsPayload(r confluence.Restrictions) output.Payload {
	return output.Payload{
		Text:   restrictionsText(r),
		Fields: map[string]any{"read": setFields(r.Read), "update": setFields(r.Update)},
	}
}

// restrictionsText prints one line per operation, naming "none" where a list is empty.
func restrictionsText(r confluence.Restrictions) string {
	return fmt.Sprintf("read %s\nupdate %s", restrictionLine(r.Read), restrictionLine(r.Update))
}

// restrictionLine renders one operation's users and groups.
func restrictionLine(set confluence.RestrictionSet) string {
	return fmt.Sprintf("users=%s groups=%s", namesOrNone(set.Users), namesOrNone(set.Groups))
}

// namesOrNone joins a name list, printing "none" for an empty one.
func namesOrNone(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ",")
}

// setFields keeps both lists as arrays, so an empty set encodes as [] rather than null.
func setFields(set confluence.RestrictionSet) map[string]any {
	users, groups := set.Users, set.Groups
	if users == nil {
		users = []string{}
	}
	if groups == nil {
		groups = []string{}
	}
	return map[string]any{"users": users, "groups": groups}
}
