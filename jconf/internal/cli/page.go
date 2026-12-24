package cli

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/confluence"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/content/md"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/output"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/pageref"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/mdselect"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/textselect"
)

// pageRow is one listing entry: a page and its depth in the listing being printed.
type pageRow struct {
	page  confluence.Page
	depth int
}

// text is the contract line; a --content body follows below it.
func (r pageRow) text() string {
	line := fmt.Sprintf("id=%s parent=%s depth=%d version=%d title=%q",
		r.page.ID, r.page.Parent, r.depth, r.page.Version, r.page.Title)
	if r.page.Markdown == "" {
		return line
	}
	return line + "\n" + strings.TrimSuffix(r.page.Markdown, "\n")
}

// fields is the same row in the JSON shape.
func (r pageRow) fields() map[string]any {
	row := map[string]any{
		"id": r.page.ID, "space": r.page.Space, "parent": r.page.Parent, "depth": r.depth,
		"version": r.page.Version, "updated": stamp(r.page.Updated), "title": r.page.Title,
		"url": r.page.URL,
	}
	if r.page.Markdown != "" {
		row["markdown"] = r.page.Markdown
	}
	return row
}

// newPageCmd groups the page commands.
func newPageCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "page",
		Short: "read and change wiki pages",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := cmd.Help(); err != nil {
				return err
			}
			return errs.New(errs.Usage, "no page subcommand")
		},
	}
	cmd.AddCommand(newPageGetCmd(), newPageChildrenCmd(), newPageTreeCmd(), newPageHistoryCmd(),
		newPageDiffCmd(), newPageCreateCmd(), newPageUpdateCmd(), newPageDeleteCmd(),
		newPageMoveCmd(), newPageCopyCmd(), newPageRestrictionsCmd())
	return cmd
}

// newPageGetCmd reads one page and prints the body below its metadata.
func newPageGetCmd() *cobra.Command {
	var sel mdselect.Selector
	cmd := &cobra.Command{
		Use:   "get <ref|--space K --title T>",
		Short: "read one page as Markdown or storage XHTML",
		Args:  usageArgs(cobra.MaximumNArgs(1)),
		RunE:  func(cmd *cobra.Command, args []string) error { return runPageGet(cmd, args, sel) },
	}
	refFlags(cmd)
	bodyFormatFlag(cmd)
	cmd.Flags().StringP("output", "o", "", "write the body to this file, uncapped")
	cmd.Flags().Func("lines", "select one line or inclusive A:B range", sel.Lines)
	cmd.Flags().Func("section", "select a unique Markdown heading and descendants", sel.Heading)
	cmd.Flags().BoolFunc("toc", "list Markdown headings and line ranges", sel.TOC)
	cmd.Flags().Bool("offline", false, "use only a cached page")
	cmd.Flags().Bool("no-cache", false, "bypass page cache")
	cmd.Flags().Bool("path", false, "return metadata and the full local Markdown path")
	return cmd
}

// runPageGet prints the capped body, or writes the uncapped one to --output.
func runPageGet(cmd *cobra.Command, args []string, sel mdselect.Selector) error {
	ref, err := referenceOf(cmd, args)
	if err != nil {
		return err
	}
	pathOnly, _ := cmd.Flags().GetBool("path")
	bypass, _ := cmd.Flags().GetBool("no-cache")
	offline, _ := cmd.Flags().GetBool("offline")
	dest, _ := cmd.Flags().GetString("output")
	format := bodyFormatOf(cmd)
	if incompatibleRead(bypass, offline, pathOnly, dest, format) {
		return errs.New(errs.Usage, "incompatible page cache flags")
	}
	if err := validateSelection(sel, pathOnly, format); err != nil {
		return err
	}
	out := &pageDestination{path: dest}
	defer out.close()
	view, err := pageForRead(cmd, args, ref, out)
	if err != nil {
		return err
	}
	return emitPageView(cmd, view, out, pathOnly, sel)
}

func validateSelection(sel mdselect.Selector, pathOnly bool, format string) error {
	if format != bodyMarkdown && format != bodyStorage {
		return errs.New(errs.Usage, "unknown body format")
	}
	if sel.Active() && (pathOnly || format != bodyMarkdown) {
		return errs.New(errs.Usage, "selectors require Markdown without --path")
	}
	return nil
}

func incompatibleRead(bypass, offline, pathOnly bool, dest, format string) bool {
	return bypass && (offline || pathOnly) || pathOnly && (dest != "" || format != bodyMarkdown)
}

func emitPageView(cmd *cobra.Command, v *pageView, out *pageDestination, pathOnly bool, sel mdselect.Selector) error {
	dest := out.path
	body := v.Page.Markdown
	if bodyFormatOf(cmd) == bodyStorage {
		body = v.Page.Body
	} else if len(v.Dropped) > 0 {
		report(cmd.ErrOrStderr(), "conversion dropped: "+strings.Join(v.Dropped, ", "))
	}
	if pathOnly {
		body = ""
	}
	body, span, err := sel.Apply(body)
	if err != nil {
		return errs.New(errs.Usage, "%s", err)
	}
	p := output.Payload{Header: metadataText(&v.Page), Fields: pageFields(&v.Page, body), Tags: v.tags, RequirePath: pathOnly}
	if v.path != "" {
		p.Fields["path"] = v.path
		p.Text += "path=" + v.path + "\n"
	}
	if sel.Active() {
		addBounds(&p, span)
	}
	if dest == "" {
		p.Text += body
	}
	if err := emit(cmd, p, optionsOf(cmd)); err != nil {
		return err
	}
	if dest != "" {
		return out.writeBody(cmd, []byte(body))
	}
	return nil
}

// emitRows renders one page listing in the requested format.
func emitRows(cmd *cobra.Command, rows []pageRow, opts options) error {
	lines := make([]string, len(rows))
	fields := make([]map[string]any, len(rows))
	for i, row := range rows {
		lines[i], fields[i] = row.text(), row.fields()
	}
	return emitModels(cmd, strings.Join(lines, "\n"), fields, opts)
}

// newPageCreateCmd creates one page from a body, converting Markdown by default.
func newPageCreateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create --space K --title T",
		Short: "create a page",
		Long: "Create one page under --parent or at the space root. The body is Markdown unless " +
			"--body-format storage says it already is storage XHTML.",
		Args: usageArgs(cobra.NoArgs),
		RunE: runPageCreate,
	}
	cmd.Flags().String("space", "", "space key the new page lives in")
	cmd.Flags().String("title", "", "title of the new page")
	cmd.Flags().String("parent", "", "parent page id; default: the space root")
	bodyFlags(cmd)
	bodyFormatFlag(cmd)
	dryRunFlag(cmd)
	return cmd
}

// runPageCreate posts one page and reports what the server stored.
func runPageCreate(cmd *cobra.Command, _ []string) error {
	spec, err := createSpecOf(cmd)
	if err != nil {
		return err
	}
	client, err := writeClient(cmd)
	if err != nil {
		return err
	}
	previewed, err := previewWrite(cmd, client, func() (*confluence.DryRun, error) {
		return client.CreateDry(cmd.Context(), spec)
	})
	if previewed || err != nil {
		return err
	}
	page, err := client.Create(cmd.Context(), spec)
	if err != nil {
		return err
	}
	return published(cmd, client, page)
}

// createSpecOf validates the create flags, then converts the body to storage.
func createSpecOf(cmd *cobra.Command) (confluence.CreateSpec, error) {
	space, err := requireFlag(cmd, "space", "pass --space with the space key")
	if err != nil {
		return confluence.CreateSpec{}, err
	}
	title, err := requireFlag(cmd, "title", "pass --title with the page title")
	if err != nil {
		return confluence.CreateSpec{}, err
	}
	body, err := bodyOf(cmd)
	if err != nil {
		return confluence.CreateSpec{}, err
	}
	storage, err := bodyForWrite(cmd, body, bodyFormatOf(cmd))
	if err != nil {
		return confluence.CreateSpec{}, err
	}
	parent, _ := cmd.Flags().GetString("parent")
	return confluence.CreateSpec{Space: space, Title: title, Parent: parent, Body: storage}, nil
}

type patchFlags struct{ lines, old, replacement []string }

func newPageUpdateCmd() *cobra.Command {
	var patch patchFlags
	cmd := &cobra.Command{
		Use:   "update <ref|--space K --title T>",
		Short: "update a page's title, body or one section",
		Long: "Replace the whole body, or only the section under --section. Every other part of " +
			"the page round-trips unchanged. --version pins the version read before the write; a " +
			"stale pin aborts before the PUT.",
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(patch.lines)+len(patch.old)+len(patch.replacement) > 0 {
				return patch.run(cmd, args)
			}
			return runPageUpdate(cmd, args)
		},
	}
	cmd.Flags().String("space", "", "space key, for a title lookup without a reference")
	cmd.Flags().String("title", "", "new title; the lookup title when --space addresses the page")
	cmd.Flags().String("section", "", "replace only this heading's section")
	cmd.Flags().StringArrayVar(&patch.lines, "lines", nil, "replace whole plain paragraphs by Markdown line range (requires --version)")
	cmd.Flags().StringArrayVar(&patch.old, "old-text", nil, "match one literal span (requires --version and --new-text)")
	cmd.Flags().StringArrayVar(&patch.replacement, "new-text", nil, "replace --old-text with literal text, possibly empty")
	cmd.Flags().Int("version", 0, "expected current version; a mismatch aborts before the write")
	cmd.Flags().Bool("minor", false, "mark the edit as minor")
	cmd.Flags().String("version-comment", "", "edit note stored with the new version")
	cmd.Flags().String("parent", "", "move the page under this parent id while updating")
	bodyFlags(cmd)
	bodyFormatFlag(cmd)
	dryRunFlag(cmd)
	return cmd
}

// runPageUpdate sends one PUT, either of the whole body or of one spliced section.
func runPageUpdate(cmd *cobra.Command, args []string) error {
	ref, title, err := updateRef(cmd, args)
	if err != nil {
		return err
	}
	spec, section, err := updateSpecOf(cmd)
	if err != nil {
		return err
	}
	spec.Title = title
	page, client, err := resolveWrite(cmd, ref)
	if err != nil {
		return err
	}
	spec.ID = page.ID
	if err := versionPin(cmd, page); err != nil {
		return err
	}
	if section != "" {
		return updateSection(cmd, client, spec, section)
	}
	return sendUpdate(cmd, client, spec)
}

func (p patchFlags) run(cmd *cobra.Command, args []string) error {
	f := cmd.Flags()
	spec := updateOptions(cmd)
	if len(args) != 1 || spec.ExpectVersion <= 0 || bodyFormatOf(cmd) != bodyMarkdown {
		return errs.New(errs.Usage, "patch requires a page id or URL, Markdown and a positive --version")
	}
	for _, name := range []string{"section", "title", "space", "parent"} {
		if f.Changed(name) {
			return errs.New(errs.Usage, "cannot combine patch with --%s", name)
		}
	}
	patch, err := p.patch(cmd)
	if err != nil {
		return err
	}
	client, err := writeClient(cmd)
	if err != nil {
		return err
	}
	_, server := client.Instance()
	id, err := patchID(args[0], server)
	if err != nil {
		return err
	}
	spec.ID, spec.Patch = id, patch
	return sendUpdate(cmd, client, spec)
}

func patchID(raw, server string) (string, error) {
	bad := errs.New(errs.Usage, "expected a page id or absolute page URL on the configured server")
	raw = strings.TrimSpace(raw)
	if strings.Trim(raw, "0123456789") != "" && !safePatchURL(raw, server) {
		return "", bad
	}
	ref, err := pageref.Parse(raw)
	if err != nil || ref.PageID == "" {
		return "", bad
	}
	return ref.PageID, nil
}

func safePatchURL(raw, server string) bool {
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.Host == "" || u.User != nil || !safePagePath(u) {
		return false
	}
	query := u.RawQuery
	return matchOrigin(u, server) == nil && consistentPageID(u.EscapedPath(), query)
}

func consistentPageID(path, query string) bool {
	q, err := url.ParseQuery(query)
	if err != nil || len(q["pageId"]) > 1 {
		return false
	}
	if q.Has("pageId") {
		pathRef, pathErr := pageref.Parse(path)
		return pathErr != nil || pathRef.PageID == q.Get("pageId")
	}
	return true
}

func (p patchFlags) patch(cmd *cobra.Command) (*md.Patch, error) {
	f := cmd.Flags()
	if len(p.lines) == 0 {
		if len(p.old) != 1 || p.old[0] == "" || len(p.replacement) != 1 || f.Changed("body") || f.Changed("body-file") {
			return nil, errs.New(errs.Usage, "pass --old-text and --new-text once without a body")
		}
		return &md.Patch{OldText: p.old[0], Replacement: p.replacement[0]}, nil
	}
	return linePatch(cmd, p.lines)
}

func linePatch(cmd *cobra.Command, lines []string) (*md.Patch, error) {
	f := cmd.Flags()
	if len(lines) != 1 || f.Changed("old-text") || f.Changed("new-text") || f.Changed("body") == f.Changed("body-file") {
		return nil, errs.New(errs.Usage, "pass --lines once with one Markdown body")
	}
	if _, err := textselect.Parse(lines[0]); err != nil {
		return nil, errs.New(errs.Usage, "%s", err)
	}
	body, err := bodyOf(cmd)
	if err != nil {
		return nil, err
	}
	return &md.Patch{Lines: lines[0], Replacement: body}, nil
}

func sendUpdate(cmd *cobra.Command, client *confluence.Client, spec confluence.UpdateSpec) error {
	previewed, err := previewWrite(cmd, client, func() (*confluence.DryRun, error) {
		return client.UpdateDry(cmd.Context(), spec)
	})
	if previewed || err != nil {
		return err
	}
	updated, err := client.Update(cmd.Context(), spec)
	if err != nil {
		return err
	}
	return published(cmd, client, updated)
}

// updateSection sends the one spliced PUT, or prints it with --dry-run.
func updateSection(cmd *cobra.Command, client *confluence.Client, spec confluence.UpdateSpec, heading string) error {
	previewed, err := previewWrite(cmd, client, func() (*confluence.DryRun, error) {
		return client.UpdateSectionDry(cmd.Context(), spec, heading)
	})
	if previewed || err != nil {
		return err
	}
	updated, err := client.UpdateSection(cmd.Context(), spec, heading)
	if err != nil {
		return err
	}
	return published(cmd, client, updated)
}

// updateRef resolves the page an update targets. A reference argument makes --title the new
// title, so only the argument or an explicit --space/--title pair names the page here.
func updateRef(cmd *cobra.Command, args []string) (pageref.Ref, string, error) {
	space, _ := cmd.Flags().GetString("space")
	title, _ := cmd.Flags().GetString("title")
	space, title = strings.TrimSpace(space), strings.TrimSpace(title)
	if len(args) == 1 {
		if space != "" {
			return pageref.Ref{}, "", errs.New(errs.Usage, "pass either a page reference or --space with --title, not both")
		}
		ref, err := pageref.Parse(args[0])
		return ref, title, err
	}
	switch {
	case space == "" && title == "":
		return pageref.Ref{}, "", errs.New(errs.Usage, "no page given").
			WithHint("pass a page id, a page URL, or --space with --title")
	case space == "" || title == "":
		return pageref.Ref{}, "", errs.New(errs.Usage, "--space and --title go together").
			WithHint("pass both, or a page id instead")
	}
	return pageref.Ref{SpaceKey: space, Title: title}, "", nil
}

func updateOptions(cmd *cobra.Command) confluence.UpdateSpec {
	var spec confluence.UpdateSpec
	spec.ExpectVersion, _ = cmd.Flags().GetInt("version")
	spec.Minor, _ = cmd.Flags().GetBool("minor")
	spec.VersionComment, _ = cmd.Flags().GetString("version-comment")
	return spec
}

// updateSpecOf reads the write flags; --section comes back apart, it is not part of the spec.
func updateSpecOf(cmd *cobra.Command) (confluence.UpdateSpec, string, error) {
	spec := updateOptions(cmd)
	body, err := bodyOf(cmd)
	if err != nil {
		return spec, "", err
	}
	format := bodyFormatOf(cmd)
	section, _ := cmd.Flags().GetString("section")
	spec.Parent, _ = cmd.Flags().GetString("parent")
	spec.Body, err = bodyForWrite(cmd, body, format)
	if err != nil {
		return spec, "", err
	}
	if section != "" {
		// The client splices the converted body into the stored one; it never converts again.
		spec.BodyIsStorage = true
		return spec, section, nil
	}
	return spec, "", nil
}

// newPageDeleteCmd deletes one page behind --force.
func newPageDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <ref|--space K --title T> --force",
		Short: "delete a page; requires --force",
		Long: "Delete one page. A delete is not recoverable through the API, so it refuses to act " +
			"on a bare reference: --force is required. --force --dry-run previews the DELETE.",
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: runPageDelete,
	}
	refFlags(cmd)
	cmd.Flags().Bool("force", false, "confirm the delete")
	dryRunFlag(cmd)
	return cmd
}

// runPageDelete refuses without --force before any request, then deletes the page.
func runPageDelete(cmd *cobra.Command, args []string) error {
	ref, err := referenceOf(cmd, args)
	if err != nil {
		return err
	}
	if force, _ := cmd.Flags().GetBool("force"); !force {
		return errs.New(errs.Usage, "refusing to delete page %s", refName(ref)).
			WithHint("rerun with --force, or with --force --dry-run to preview")
	}
	page, client, err := resolveWrite(cmd, ref)
	if err != nil {
		return err
	}
	previewed, err := previewWrite(cmd, client, func() (*confluence.DryRun, error) {
		return client.DeleteDry(cmd.Context(), page.ID)
	})
	if previewed || err != nil {
		return err
	}
	if err := client.Delete(cmd.Context(), page.ID); err != nil {
		return err
	}
	forgetPage(cmd, client, page.ID)
	return emit(cmd, output.Payload{Text: "id=" + page.ID, Fields: map[string]any{"id": page.ID}}, optionsOf(cmd))
}

// newPageMoveCmd re-parents one page, optionally into another space.
func newPageMoveCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "move <ref> --parent ID|--space K",
		Short: "move a page to another parent or space",
		Long: "Move one page. --space is the destination space here, so the page is addressed by " +
			"its reference argument, not by a --space/--title lookup.",
		Args: usageArgs(cobra.ExactArgs(1)),
		RunE: runPageMove,
	}
	cmd.Flags().String("parent", "", "new parent page id")
	cmd.Flags().String("space", "", "destination space key")
	cmd.Flags().Int("version", 0, "expected current version; a mismatch aborts before the write")
	dryRunFlag(cmd)
	return cmd
}

// runPageMove sends the page back with a new parent and/or space key.
func runPageMove(cmd *cobra.Command, args []string) error {
	parent, _ := cmd.Flags().GetString("parent")
	space, _ := cmd.Flags().GetString("space")
	if strings.TrimSpace(parent) == "" && strings.TrimSpace(space) == "" {
		return errs.New(errs.Usage, "no destination given").WithHint("pass --parent, --space, or both")
	}
	page, client, err := resolveArgWrite(cmd, args)
	if err != nil {
		return err
	}
	if err := versionPin(cmd, page); err != nil {
		return err
	}
	previewed, err := previewWrite(cmd, client, func() (*confluence.DryRun, error) {
		return client.MoveDry(cmd.Context(), page.ID, parent, space)
	})
	if previewed || err != nil {
		return err
	}
	moved, err := client.Move(cmd.Context(), page.ID, parent, space)
	if err != nil {
		return err
	}
	return published(cmd, client, moved)
}

// newPageCopyCmd clones one page into another space under a new title.
func newPageCopyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "copy <ref> --space K --title T",
		Short: "copy a page into another space under a new title",
		Long: "Copy one page's body into a new page. --space and --title are the destination, so " +
			"the source is addressed by its reference argument.",
		Args: usageArgs(cobra.ExactArgs(1)),
		RunE: runPageCopy,
	}
	cmd.Flags().String("space", "", "space key the copy lands in")
	cmd.Flags().String("title", "", "title of the copy")
	cmd.Flags().String("parent", "", "parent page id for the copy")
	cmd.Flags().Bool("with-attachments", false, "re-upload every source attachment")
	dryRunFlag(cmd)
	return cmd
}

// runPageCopy creates the copy, then re-uploads the attachments when asked.
func runPageCopy(cmd *cobra.Command, args []string) error {
	space, err := requireFlag(cmd, "space", "pass --space with the destination space key")
	if err != nil {
		return err
	}
	title, err := requireFlag(cmd, "title", "pass --title with the new page title")
	if err != nil {
		return err
	}
	parent, _ := cmd.Flags().GetString("parent")
	withFiles, _ := cmd.Flags().GetBool("with-attachments")
	page, client, err := resolveArgWrite(cmd, args)
	if err != nil {
		return err
	}
	previewed, err := previewWrite(cmd, client, func() (*confluence.DryRun, error) {
		return client.CopyDry(cmd.Context(), page.ID, space, title, parent, withFiles)
	})
	if previewed || err != nil {
		return err
	}
	created, err := client.Copy(cmd.Context(), page.ID, space, title, parent, withFiles)
	if err != nil {
		return err
	}
	return published(cmd, client, created)
}

// dryRunFlag adds --dry-run to one write command.
func dryRunFlag(cmd *cobra.Command) {
	cmd.Flags().Bool("dry-run", false, "build and print the request, send nothing")
}

// writeClient builds the client with --dry-run set, which newClient has no way to carry.
func writeClient(cmd *cobra.Command) (*confluence.Client, error) {
	dry, _ := cmd.Flags().GetBool("dry-run")
	return newClientDry(cmd, dry)
}

// previewWrite prints the built request when --dry-run is on; previewed means nothing is left to do.
func previewWrite(cmd *cobra.Command, client *confluence.Client, build func() (*confluence.DryRun, error)) (bool, error) {
	if !client.DryRunEnabled() {
		return false, nil
	}
	dry, err := build()
	if err != nil {
		return true, err
	}
	return true, emitDryRun(cmd, dry, optionsOf(cmd))
}

// emitDryRun prints the method and path, with the exact request body below them.
func emitDryRun(cmd *cobra.Command, dry *confluence.DryRun, opts options) error {
	text := dry.Method + " " + dry.Path
	fields := map[string]any{"method": dry.Method, "path": dry.Path}
	if len(dry.Body) > 0 {
		text += "\n" + string(dry.Body)
		fields["body"] = string(dry.Body)
	}
	return emit(cmd, output.Payload{Text: text, Fields: fields}, opts)
}

// resolveWrite fetches the page a write targets through the --dry-run aware client.
func resolveWrite(cmd *cobra.Command, ref pageref.Ref) (*confluence.Page, *confluence.Client, error) {
	client, err := writeClient(cmd)
	if err != nil {
		return nil, nil, err
	}
	page, err := fetchRef(cmd, client, ref)
	if err != nil {
		return nil, nil, err
	}
	return page, client, nil
}

// resolveArgWrite is resolveWrite for move and copy, which take --space for the destination.
func resolveArgWrite(cmd *cobra.Command, args []string) (*confluence.Page, *confluence.Client, error) {
	ref, err := pageref.Parse(args[0])
	if err != nil {
		return nil, nil, err
	}
	return resolveWrite(cmd, ref)
}

// refName renders a reference for a message; naming a page here must not cost a request.
func refName(ref pageref.Ref) string {
	if ref.PageID != "" {
		return ref.PageID
	}
	return fmt.Sprintf("%q in space %s", ref.Title, ref.SpaceKey)
}

// versionPin enforces --version: a stale pin aborts before any write reaches the server.
func versionPin(cmd *cobra.Command, page *confluence.Page) error {
	pinned, _ := cmd.Flags().GetInt("version")
	if pinned != 0 && pinned != page.Version {
		return errs.New(errs.Conflict, "version conflict: pinned %d, server has %d", pinned, page.Version)
	}
	return nil
}

// bodyFlags adds the two body sources; exactly one of them is required.
func bodyFlags(cmd *cobra.Command) {
	cmd.Flags().String("body", "", "body text to send")
	cmd.Flags().String("body-file", "", "read the body from this file, or - for stdin")
}

// bodyOf reads whichever body source the caller gave.
func bodyOf(cmd *cobra.Command) (string, error) {
	body, _ := cmd.Flags().GetString("body")
	file, _ := cmd.Flags().GetString("body-file")
	return bodySource(cmd, body, file)
}

// bodyForWrite converts the body to storage XHTML unless --body-format says it already is, and
// reports what Markdown cannot express instead of dropping it silently.
func bodyForWrite(cmd *cobra.Command, body, format string) (string, error) {
	switch format {
	case bodyStorage:
		return body, nil
	case bodyMarkdown:
		storage, dropped, err := md.MarkdownToStorageWithDrops([]byte(body))
		if err != nil {
			return "", err
		}
		if len(dropped) > 0 {
			report(cmd.ErrOrStderr(), "conversion dropped: "+strings.Join(dropped, ", "))
		}
		return string(storage), nil
	}
	return "", errs.New(errs.Usage, "unknown body format %q", format).WithHint("use markdown or storage")
}

// requireFlag returns a trimmed flag value, or a usage error naming the flag.
func requireFlag(cmd *cobra.Command, name, hint string) (string, error) {
	value, _ := cmd.Flags().GetString(name)
	if strings.TrimSpace(value) == "" {
		return "", errs.New(errs.Usage, "no %s given", name).WithHint("%s", hint)
	}
	return strings.TrimSpace(value), nil
}

// writePayload reports the one page a write produced.
func writePayload(page *confluence.Page) output.Payload {
	text := fmt.Sprintf("id=%s version=%d url=%s\n", page.ID, page.Version, page.URL)
	fields := map[string]any{
		"id": page.ID, "title": page.Title, "space": page.Space,
		"version": page.Version, "parent": page.Parent, "url": page.URL,
	}
	return output.Payload{Text: text, Fields: fields}
}
