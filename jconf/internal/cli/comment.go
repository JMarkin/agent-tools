package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/confluence"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/output"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/pageref"
)

// listCap mirrors the client's pagination cap: Comments and Attachments return bare items, so a
// walk stopped by the cap can only be inferred from the item count.
// shortcut: infer truncation from the count, upgrade when those readers return PageSlice.
const listCap = 1000

// newCommentCmd groups the comment commands.
func newCommentCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "comment",
		Short: "read and write page comments",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := cmd.Help(); err != nil {
				return err
			}
			return errs.New(errs.Usage, "no comment subcommand")
		},
	}
	cmd.AddCommand(newCommentListCmd(), newCommentAddCmd())
	return cmd
}

// newCommentListCmd lists the footer and inline comments of one page.
func newCommentListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list <ref|--space K --title T>",
		Short: "list a page's footer and inline comments",
		Args:  usageArgs(cobra.MaximumNArgs(1)),
		RunE:  runCommentList,
	}
	refFlags(cmd)
	limitFlags(cmd)
	bodyFormatFlag(cmd)
	cmd.Flags().Bool("inline", false, "only inline comments")
	return cmd
}

// runCommentList prints one line per comment, or the same comments as JSON.
func runCommentList(cmd *cobra.Command, args []string) error {
	page, client, err := resolvePage(cmd, args)
	if err != nil {
		return err
	}
	limit, all := paging(cmd)
	comments, err := client.Comments(cmd.Context(), page.ID, limit, all)
	if err != nil {
		return err
	}
	noteCapped(cmd, all, len(comments))
	inlineOnly, _ := cmd.Flags().GetBool("inline")
	text, rows, err := renderComments(cmd, comments, inlineOnly)
	if err != nil {
		return err
	}
	opts := optionsOf(cmd)
	if text == "" && opts.format == output.Text {
		return emit(cmd, output.Payload{Text: "no comments"}, opts)
	}
	return emitModels(cmd, text, rows, opts)
}

// renderComments converts each comment body and drops the ones --inline excludes.
func renderComments(cmd *cobra.Command, comments []confluence.Comment, inlineOnly bool) (string, []confluence.Comment, error) {
	format := bodyFormatOf(cmd)
	lines := make([]string, 0, len(comments))
	rows := make([]confluence.Comment, 0, len(comments))
	for _, comment := range comments {
		if inlineOnly && !comment.Inline {
			continue
		}
		body, err := renderBody(cmd, comment.Body, format)
		if err != nil {
			return "", nil, err
		}
		lines = append(lines, commentLine(comment, body))
		comment.Body = body // the rendered form is what every format reports
		rows = append(rows, comment)
	}
	return strings.Join(lines, "\n"), rows, nil
}

// commentLine is the contract line; resolved reports whether an inline thread is settled.
func commentLine(comment confluence.Comment, body string) string {
	return fmt.Sprintf("id=%s author=%s at=%s inline=%t resolved=%t %s",
		comment.ID, comment.Author, stamp(comment.Created), comment.Inline,
		comment.Resolved != "", strings.TrimSpace(body))
}

// newCommentAddCmd posts a footer comment, a reply, or a new inline thread.
func newCommentAddCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add <ref|--space K --title T> (--body S | --body-file PATH | -)",
		Short: "post a comment, a reply, or an inline comment",
		Long: "Post a footer comment by default. --reply-to answers an existing comment and works " +
			"for footer and inline parents alike: no location is sent, the server derives it, and the " +
			"page reference may be omitted because the parent names the page. " +
			"--inline anchors a NEW thread on --text: the occurrence count is derived from the " +
			"page body, so there is no --match-count flag. The body is Markdown.",
		Args: usageArgs(cobra.RangeArgs(0, 2)),
		RunE: runCommentAdd,
	}
	refFlags(cmd)
	bodyFlags(cmd)
	dryRunFlag(cmd)
	cmd.Flags().String("reply-to", "", "comment id to answer")
	cmd.Flags().Bool("inline", false, "anchor a new inline thread on --text")
	cmd.Flags().String("text", "", "page text the inline comment anchors on")
	cmd.Flags().Int("match-index", 0, "which occurrence of --text to anchor on, from 0")
	return cmd
}

// commentSpec is one comment to post: a footer comment, a reply or a new inline thread.
type commentSpec struct {
	ref        pageref.Ref
	body       string
	replyTo    string
	inline     bool
	text       string
	matchIndex int
}

// runCommentAdd validates the flags, then posts the comment or previews the POST.
func runCommentAdd(cmd *cobra.Command, args []string) error {
	spec, err := commentSpecOf(cmd, args)
	if err != nil {
		return err
	}
	client, err := writeClient(cmd)
	if err != nil {
		return err
	}
	previewed, err := previewWrite(cmd, client, func() (*confluence.DryRun, error) {
		return commentDry(cmd, client, spec)
	})
	if previewed || err != nil {
		return err
	}
	comment, err := commentPost(cmd, client, spec)
	if err != nil {
		return err
	}
	return emit(cmd, commentPayload(comment), optionsOf(cmd))
}

// commentSpecOf reads the reference, the body and the three posting modes.
func commentSpecOf(cmd *cobra.Command, args []string) (commentSpec, error) {
	refArgs, body, err := commentInput(cmd, args)
	if err != nil {
		return commentSpec{}, err
	}
	spec := commentSpec{body: body}
	spec.replyTo, _ = cmd.Flags().GetString("reply-to")
	spec.ref, err = commentRef(cmd, refArgs, spec.replyTo)
	if err != nil {
		return commentSpec{}, err
	}
	spec.inline, _ = cmd.Flags().GetBool("inline")
	spec.text, _ = cmd.Flags().GetString("text")
	spec.matchIndex, _ = cmd.Flags().GetInt("match-index")
	return spec, spec.validate()
}

// commentRef resolves the page a comment targets; a reply may omit it, its parent names the page.
func commentRef(cmd *cobra.Command, args []string, replyTo string) (pageref.Ref, error) {
	space, _ := cmd.Flags().GetString("space")
	title, _ := cmd.Flags().GetString("title")
	named := strings.TrimSpace(space) != "" || strings.TrimSpace(title) != ""
	if replyTo != "" && len(args) == 0 && !named {
		return pageref.Ref{}, nil
	}
	return referenceOf(cmd, args)
}

// validate rejects the flag combinations the API would answer with a meaningless comment.
func (s commentSpec) validate() error {
	switch {
	case s.inline && s.replyTo != "":
		return errs.New(errs.Usage, "--inline and --reply-to are mutually exclusive").
			WithHint("--inline anchors a new thread, --reply-to answers an existing one")
	case s.inline && strings.TrimSpace(s.text) == "":
		return errs.New(errs.Usage, "--inline needs --text with the page text to anchor on")
	case s.matchIndex < 0:
		return errs.New(errs.Usage, "match index %d must not be negative", s.matchIndex)
	}
	return nil
}

// commentInput reads the body and returns the arguments left for the reference; a trailing "-"
// means stdin, the same way --body-file - does.
func commentInput(cmd *cobra.Command, args []string) (refArgs []string, body string, err error) {
	if len(args) < 2 {
		body, err = bodyOf(cmd)
		return args, body, err
	}
	if args[1] != "-" {
		return nil, "", errs.New(errs.Usage, "unexpected argument %q", args[1]).
			WithHint("pass the body with --body, --body-file, or - for stdin")
	}
	body, err = bodySource(cmd, "", "-")
	return args[:1], body, err
}

// commentPost sends the one comment the spec describes.
func commentPost(cmd *cobra.Command, client *confluence.Client, spec commentSpec) (*confluence.Comment, error) {
	if spec.replyTo != "" {
		if err := checkReplyPage(cmd, client, spec); err != nil {
			return nil, err
		}
		return client.Reply(cmd.Context(), spec.replyTo, spec.body)
	}
	page, err := fetchRef(cmd, client, spec.ref)
	if err != nil {
		return nil, err
	}
	if spec.inline {
		return client.AddInline(cmd.Context(), page.ID, spec.body, spec.text, spec.matchIndex)
	}
	return client.Add(cmd.Context(), page.ID, spec.body)
}

// commentDry builds the same request without sending it.
func commentDry(cmd *cobra.Command, client *confluence.Client, spec commentSpec) (*confluence.DryRun, error) {
	if spec.replyTo != "" {
		if err := checkReplyPage(cmd, client, spec); err != nil {
			return nil, err
		}
		return client.ReplyDry(cmd.Context(), spec.replyTo, spec.body)
	}
	page, err := fetchRef(cmd, client, spec.ref)
	if err != nil {
		return nil, err
	}
	if spec.inline {
		return client.AddInlineDry(cmd.Context(), page.ID, spec.body, spec.text, spec.matchIndex)
	}
	return client.AddDry(cmd.Context(), page.ID, spec.body)
}

// checkReplyPage fails when the parent comment is not on the page the caller named, so a reply
// never lands on a page the caller did not ask for.
func checkReplyPage(cmd *cobra.Command, client *confluence.Client, spec commentSpec) error {
	if spec.ref.PageID == "" && spec.ref.Title == "" {
		return nil
	}
	page, err := fetchRef(cmd, client, spec.ref)
	if err != nil {
		return err
	}
	comments, err := client.Comments(cmd.Context(), page.ID, 0, true)
	if err != nil {
		return err
	}
	for _, comment := range comments {
		if comment.ID == spec.replyTo {
			return nil
		}
	}
	return errs.New(errs.Usage, "comment %s is not on page %s", spec.replyTo, page.ID).
		WithHint("check the parent id, or pass the page the comment belongs to")
}

// commentPayload reports the comment just posted.
func commentPayload(comment *confluence.Comment) output.Payload {
	return output.Payload{
		Text: fmt.Sprintf("id=%s url=%s\n", comment.ID, comment.URL),
		Fields: map[string]any{
			"id": comment.ID, "url": comment.URL, "page_id": comment.PageID,
			"parent_id": comment.ParentID, "inline": comment.Inline,
		},
	}
}

// noteCapped reports a walk that stopped at the client's cap; the exit code stays 0.
func noteCapped(cmd *cobra.Command, all bool, items int) {
	if all && items >= listCap {
		report(cmd.ErrOrStderr(), "more results exist: rerun with --limit")
	}
}
