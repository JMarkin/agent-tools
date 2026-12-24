package cli

import (
	"encoding/json"
	"fmt"
	"golang.org/x/sys/unix"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/confluence"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/content/md"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/output"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/pageref"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/textcap"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/textselect"
)

const (
	// bodyCap bounds one body argument; a larger body belongs to a file anyway.
	bodyCap = 5 << 20
	// bodyMarkdown is the default body representation; storage is the macro escape hatch.
	bodyMarkdown = "markdown"
	bodyStorage  = "storage"
)

// resolvePage turns the reference argument or the --space/--title pair into one fetched page.
func resolvePage(cmd *cobra.Command, args []string) (*confluence.Page, *confluence.Client, error) {
	ref, err := referenceOf(cmd, args)
	if err != nil {
		return nil, nil, err
	}
	client, err := newClient(cmd)
	if err != nil {
		return nil, nil, err
	}
	page, err := incidentalPage(cmd, client, ref)
	if err != nil {
		return nil, nil, err
	}
	return page, client, nil
}

// referenceOf validates the single reference form in use: one argument or the title pair.
func referenceOf(cmd *cobra.Command, args []string) (pageref.Ref, error) {
	space, _ := cmd.Flags().GetString("space")
	title, _ := cmd.Flags().GetString("title")
	space, title = strings.TrimSpace(space), strings.TrimSpace(title)
	switch {
	case space == "" && title == "" && len(args) == 1:
		return pageref.Parse(args[0])
	case space == "" && title == "":
		return pageref.Ref{}, errs.New(errs.Usage, "no page given").
			WithHint("pass a page id, a page URL, or --space with --title")
	case space == "" || title == "":
		return pageref.Ref{}, errs.New(errs.Usage, "--space and --title go together").
			WithHint("pass both, or a page id instead")
	case len(args) == 1:
		return pageref.Ref{}, errs.New(errs.Usage, "pass either a page reference or --space with --title, not both")
	}
	return pageref.Ref{SpaceKey: space, Title: title}, nil
}

// fetchRef reads the referenced page: by id when the reference carries one, else by title.
func fetchRef(cmd *cobra.Command, client *confluence.Client, ref pageref.Ref) (*confluence.Page, error) {
	if ref.PageID != "" {
		return client.Get(cmd.Context(), ref.PageID)
	}
	return client.GetByTitle(cmd.Context(), ref.SpaceKey, ref.Title)
}

// bodySource reads the one body source in use: --body S, --body-file PATH or --body-file -.
func bodySource(cmd *cobra.Command, bodyArg, fileFlag string) (string, error) {
	var raw []byte
	switch {
	case bodyArg != "" && fileFlag != "":
		return "", errs.New(errs.Usage, "pass one of --body or --body-file, not both")
	case bodyArg != "":
		raw = []byte(bodyArg)
		if len(raw) > bodyCap {
			return "", tooLarge()
		}
	case fileFlag != "":
		read, err := readBody(cmd, fileFlag)
		if err != nil {
			return "", err
		}
		raw = read
	default:
		return "", errs.New(errs.Usage, "no body given").WithHint("pass --body or --body-file")
	}
	if strings.TrimSpace(string(raw)) == "" {
		return "", errs.New(errs.Usage, "empty body")
	}
	return string(raw), nil
}

// readBody reads --body-file, with "-" meaning stdin, and refuses more than bodyCap bytes.
func readBody(cmd *cobra.Command, path string) ([]byte, error) {
	if path == "-" {
		return readCapped(cmd.InOrStdin())
	}
	file, err := os.Open(path) // #nosec G304 -- the path is the caller's argument.
	if err != nil {
		return nil, errs.Wrap(errs.Usage, err, "read body file %s", path)
	}
	defer func() { _ = file.Close() }()
	return readCapped(file)
}

// readCapped reads one body and rejects anything over the cap instead of truncating it.
func readCapped(r io.Reader) ([]byte, error) {
	raw, over, err := textcap.Read(r, bodyCap)
	if err != nil {
		return nil, errs.Wrap(errs.Usage, err, "read body")
	}
	if over {
		return nil, tooLarge()
	}
	return raw, nil
}

// tooLarge reports a body over the cap; the cap is stated so the caller can split it.
func tooLarge() error {
	return errs.New(errs.Usage, "body is larger than %d bytes", bodyCap)
}

// writeBody writes the uncapped body and reports it; --max-bytes never applies to a file.
func (d *pageDestination) writeBody(cmd *cobra.Command, body []byte) error {
	path := d.path
	f, err := d.dir.OpenFile(filepath.Base(path), os.O_WRONLY|os.O_CREATE|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0o600)
	if err != nil {
		return errs.Wrap(errs.Failure, err, "write %s", path)
	}
	info, err := f.Stat()
	if err != nil || !regularOutput(info) {
		_ = f.Close()
		return errs.New(errs.Usage, "unsafe output file")
	}
	if err = f.Truncate(0); err == nil {
		_, err = f.Write(body)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return errs.Wrap(errs.Failure, err, "write %s", path)
	}
	report(cmd.ErrOrStderr(), fmt.Sprintf("wrote %d bytes to %s", len(body), path))
	return nil
}

// emit renders one payload through the shared layer and reports truncation on stderr.
func emit(cmd *cobra.Command, payload output.Payload, opts options) error {
	info, err := output.Render(cmd.OutOrStdout(), payload, output.Options{
		Format:   opts.format,
		MaxBytes: opts.maxBytes,
	})
	if err != nil {
		return err
	}
	if info.Truncated {
		report(cmd.ErrOrStderr(), fmt.Sprintf("truncated: kept %d bytes", info.Bytes))
	}
	return nil
}

// emitModels renders a listing whose JSON form is the rows themselves and whose text form is one
// line per row, so a caller never sees a hand-built JSON shape drift from the model.
func emitModels[T any](cmd *cobra.Command, text string, rows []T, opts options) error {
	if opts.format == output.Text {
		return emit(cmd, output.Payload{Text: text}, opts)
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return errs.Wrap(errs.Failure, err, "encode json")
	}
	return emit(cmd, output.Payload{Text: string(raw)}, options{format: output.Text, maxBytes: opts.maxBytes})
}

// noteMore reports a walk that stopped at the cap; the exit code stays 0.
func noteMore(cmd *cobra.Command, slice confluence.PageSlice[confluence.Page]) {
	if slice.Truncated {
		report(cmd.ErrOrStderr(), "more results exist: rerun with --limit")
	}
}

// renderBody converts the storage body to the requested format and notes what it dropped.
func renderBody(cmd *cobra.Command, body, format string) (string, error) {
	switch format {
	case bodyStorage:
		return body, nil
	case bodyMarkdown:
		result, err := md.ConvertStorage([]byte(body), md.Options{})
		if err != nil {
			return "", err
		}
		if len(result.Dropped) > 0 {
			report(cmd.ErrOrStderr(), "conversion dropped: "+strings.Join(result.Dropped, ", "))
		}
		return result.Markdown, nil
	}
	return "", errs.New(errs.Usage, "unknown body format %q", format).WithHint("use markdown or storage")
}

// stamp renders the RFC 3339 UTC form the contract shows; a zero time stays empty.
func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// metadataText is the two-line header contracts/cli.md fixes for one page read.
func metadataText(page *confluence.Page) string {
	return fmt.Sprintf("id=%s space=%s version=%d updated=%s parent=%s title=%q\nurl=%s\n",
		page.ID, page.Space, page.Version, stamp(page.Updated), page.Parent, page.Title, page.URL)
}

func addBounds(p *output.Payload, s textselect.Span) {
	p.Tags = append(p.Tags, ":partial")
	if s.First != 0 {
		p.Fields["line_start"], p.Fields["line_end"] = s.First, s.Last
		p.Text += fmt.Sprintf("lines=%d:%d ", s.First, s.Last)
	}
	p.Fields["total_lines"] = s.Total
	p.Text += fmt.Sprintf("total_lines=%d\n", s.Total)
}

// pageFields is the JSON shape of one page read.
func pageFields(page *confluence.Page, body string) map[string]any {
	return map[string]any{
		"id": page.ID, "title": page.Title, "space": page.Space,
		"version": page.Version, "updated": stamp(page.Updated), "url": page.URL,
		"parent": page.Parent, "body": body, "labels": labelNames(page.Labels),
	}
}

// labelNames flattens the labels; a page without labels reports an empty array.
func labelNames(labels []confluence.Label) []string {
	names := make([]string, len(labels))
	for i, label := range labels {
		names[i] = label.Name
	}
	return names
}

// refFlags adds the title-lookup pair; the two flags always go together.
func refFlags(cmd *cobra.Command) {
	cmd.Flags().String("space", "", "space key, with --title, for a title lookup")
	cmd.Flags().String("title", "", "exact page title; requires --space")
}

// bodyFormatFlag adds --body-format with the Markdown default.
func bodyFormatFlag(cmd *cobra.Command) {
	cmd.Flags().String("body-format", bodyMarkdown, "body representation: markdown or storage")
}

// limitFlags adds the pagination pair every listing takes.
func limitFlags(cmd *cobra.Command) {
	cmd.Flags().Int("limit", confluence.DefaultLimit, "items to request per call")
	cmd.Flags().Bool("all", false, "follow pagination to the 1000-item cap")
}

// paging reads the pagination pair.
func paging(cmd *cobra.Command) (limit int, all bool) {
	limit, _ = cmd.Flags().GetInt("limit")
	all, _ = cmd.Flags().GetBool("all")
	return limit, all
}

// bodyFormatOf reads --body-format, which every body-reading command declares.
func bodyFormatOf(cmd *cobra.Command) string {
	value, _ := cmd.Flags().GetString("body-format")
	return value
}
