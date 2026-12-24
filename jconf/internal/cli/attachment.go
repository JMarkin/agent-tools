package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/confluence"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/output"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/pageref"
)

// imageTypes are the media types `attachment images` keeps when the server names one.
var imageTypes = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/gif": true,
	"image/webp": true, "image/svg+xml": true, "image/bmp": true,
}

// imageExtensions is the fallback for an attachment the server gave no media type.
var imageExtensions = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true,
	".gif": true, ".webp": true, ".svg": true, ".bmp": true,
}

// newAttachmentCmd groups the attachment commands.
func newAttachmentCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "attachment",
		Short: "list, download, upload and delete page attachments",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := cmd.Help(); err != nil {
				return err
			}
			return errs.New(errs.Usage, "no attachment subcommand")
		},
	}
	cmd.AddCommand(newAttachmentListCmd(), newAttachmentDownloadCmd(), newAttachmentImagesCmd(),
		newAttachmentUploadCmd(), newAttachmentDeleteCmd())
	return cmd
}

// newAttachmentListCmd lists a page's files, optionally filtered by name.
func newAttachmentListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list <ref|--space K --title T>",
		Short: "list a page's attachments",
		Args:  usageArgs(cobra.MaximumNArgs(1)),
		RunE:  runAttachmentList,
	}
	refFlags(cmd)
	limitFlags(cmd)
	cmd.Flags().String("name", "", "only the attachment with this server-side filename")
	return cmd
}

// runAttachmentList prints one line per file, or the same files as JSON.
func runAttachmentList(cmd *cobra.Command, args []string) error {
	page, client, err := resolvePage(cmd, args)
	if err != nil {
		return err
	}
	limit, all := paging(cmd)
	name, _ := cmd.Flags().GetString("name")
	files, err := client.Attachments(cmd.Context(), page.ID, strings.TrimSpace(name), limit, all)
	if err != nil {
		return err
	}
	noteCapped(cmd, all, len(files))
	return emitModels(cmd, attachmentText(files), files, optionsOf(cmd))
}

// attachmentText is the contract line: the link stays the site-relative one the API returned.
func attachmentText(files []confluence.Attachment) string {
	lines := make([]string, len(files))
	for i, file := range files {
		lines[i] = fmt.Sprintf("id=%s name=%s type=%s size=%d version=%d %s",
			file.ID, file.Name, file.MediaType, file.Size, file.Version, file.Download)
	}
	return strings.Join(lines, "\n")
}

// newAttachmentDownloadCmd downloads one file by id, or every file of a page with --all.
func newAttachmentDownloadCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "download <attachment-id> [-o FILE] | <ref|--space K --title T> --all -o DIR",
		Short: "download one attachment, or every attachment of a page",
		Long: "Download one file by the numeric attachment id `attachment list` prints, written to " +
			"-o or, without it, to ./<server filename>. With --all the argument is a page " +
			"reference and -o is the directory every file lands in. An existing file is never " +
			"overwritten.",
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: runAttachmentDownload,
	}
	refFlags(cmd)
	limitFlags(cmd)
	cmd.Flags().StringP("output", "o", "", "file to write, or the directory --all writes into")
	return cmd
}

// runAttachmentDownload splits the two forms: one id with -o, or a page with --all and -o DIR.
func runAttachmentDownload(cmd *cobra.Command, args []string) error {
	out, _ := cmd.Flags().GetString("output")
	if all, _ := cmd.Flags().GetBool("all"); all {
		return downloadPage(cmd, args, out, false)
	}
	if len(args) != 1 {
		return errs.New(errs.Usage, "no attachment id given").
			WithHint("pass the numeric id, or a page reference with --all -o DIR")
	}
	return downloadOne(cmd, args[0], out)
}

// newAttachmentImagesCmd is the images-only form of download --all.
func newAttachmentImagesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "images <ref|--space K --title T> -o DIR",
		Short: "download every image attached to a page",
		Long: "Download every image of a page into -o. A file counts as an image when its media " +
			"type is an image type, or, when the server named none, when its extension is a " +
			"known image one.",
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: runAttachmentImages,
	}
	refFlags(cmd)
	limitFlags(cmd)
	cmd.Flags().StringP("output", "o", "", "directory the images are written to")
	return cmd
}

// runAttachmentImages walks every attachment and keeps the images.
func runAttachmentImages(cmd *cobra.Command, args []string) error {
	out, _ := cmd.Flags().GetString("output")
	return downloadPage(cmd, args, out, true)
}

// downloadPage writes every attachment of a page, or every image when images is set.
func downloadPage(cmd *cobra.Command, args []string, dir string, images bool) error {
	client, pageID, err := downloadPageTarget(cmd, args, dir)
	if err != nil {
		return err
	}
	limit, _ := paging(cmd)
	files, err := client.Attachments(cmd.Context(), pageID, "", limit, true)
	if err != nil {
		return err
	}
	limitBytes, err := downloadCap(cmd)
	if err != nil {
		return err
	}
	for _, file := range files {
		if images && !isImage(file) {
			continue
		}
		path := filepath.Join(dir, filepath.Base(file.Name))
		if err := saveAttachment(cmd, client, file, path, limitBytes); err != nil {
			return err
		}
	}
	return nil
}

// downloadPageTarget validates the directory and resolves the page the files belong to.
func downloadPageTarget(cmd *cobra.Command, args []string, dir string) (*confluence.Client, string, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, "", errs.New(errs.Usage, "downloading every attachment needs -o with a directory").
			WithHint("pass -o DIR")
	}
	ref, err := referenceOf(cmd, args)
	if err != nil {
		return nil, "", err
	}
	client, err := newClient(cmd)
	if err != nil {
		return nil, "", err
	}
	page, err := incidentalPage(cmd, client, ref)
	if err != nil {
		return nil, "", err
	}
	return client, page.ID, nil
}

// downloadOne resolves the id to its download link, then writes the file.
func downloadOne(cmd *cobra.Command, id, out string) error {
	client, err := newClient(cmd)
	if err != nil {
		return err
	}
	file, err := attachmentByID(cmd, client, id)
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) == "" {
		out = filepath.Base(file.Name)
	}
	limitBytes, err := downloadCap(cmd)
	if err != nil {
		return err
	}
	return saveAttachment(cmd, client, file, out, limitBytes)
}

// attachmentByID reads one attachment's metadata: the download link and the server filename.
// The id form has no page reference, so the content entity is the only way to the link.
func attachmentByID(cmd *cobra.Command, client *confluence.Client, id string) (confluence.Attachment, error) {
	if _, err := strconv.ParseUint(id, 10, 64); err != nil {
		return confluence.Attachment{}, errs.New(errs.Usage, "%q is not an attachment id", id).
			WithHint("pass the numeric id attachment list prints")
	}
	file, err := client.Attachment(cmd.Context(), id)
	if err != nil {
		return confluence.Attachment{}, err
	}
	return *file, nil
}

// isImage decides by media type first: a server that names none leaves only the extension.
func isImage(file confluence.Attachment) bool {
	if imageTypes[strings.ToLower(file.MediaType)] {
		return true
	}
	return file.MediaType == "" && imageExtensions[strings.ToLower(filepath.Ext(file.Name))]
}

// downloadCap reads the target's cap; the client only knows the bytes it has already read.
func downloadCap(cmd *cobra.Command) (int64, error) {
	target, err := loadTarget(cmd)
	if err != nil {
		return 0, err
	}
	limit, err := target.DownloadCap()
	if err != nil {
		return 0, errs.Wrap(errs.Config, err, "target %q max_download", target.Name)
	}
	return limit, nil
}

// saveAttachment downloads one file under the cap and reports what it wrote.
func saveAttachment(cmd *cobra.Command, client *confluence.Client, file confluence.Attachment, path string, limit int64) error {
	data, err := client.Download(cmd.Context(), file.Download, file.Name, limit)
	if err != nil {
		return err
	}
	if err := writeDownload(path, data); err != nil {
		return err
	}
	report(cmd.ErrOrStderr(), fmt.Sprintf("wrote %d bytes to %s", len(data), path))
	return nil
}

// writeDownload goes through a temp file in the target directory, so a failure leaves no partial.
func writeDownload(path string, data []byte) (err error) {
	if err := refuseExisting(path); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".jconf-download-*")
	if err != nil {
		return errs.Wrap(errs.Failure, err, "create a temp file next to %s", path)
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		return errs.Wrap(errs.Failure, err, "write %s", tmp.Name())
	}
	if err = tmp.Close(); err != nil {
		return errs.Wrap(errs.Failure, err, "close %s", tmp.Name())
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return errs.Wrap(errs.Failure, err, "rename to %s", path)
	}
	return nil
}

// refuseExisting keeps a download from overwriting a file the caller may still want.
func refuseExisting(path string) error {
	_, err := os.Stat(path)
	if err == nil {
		return errs.New(errs.Usage, "%s already exists", path).WithHint("remove it, or pass another -o")
	}
	if !errors.Is(err, os.ErrNotExist) {
		return errs.Wrap(errs.Failure, err, "check %s", path)
	}
	return nil
}

// newAttachmentUploadCmd uploads one or more local files, one request per file.
func newAttachmentUploadCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "upload <ref|--space K --title T> --file PATH",
		Short: "upload files as attachments, one request per file",
		Long: "Upload every --file. A filename the page already carries becomes a new version of " +
			"that attachment, which the report shows. A missing local file aborts before any " +
			"request.",
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: runAttachmentUpload,
	}
	refFlags(cmd)
	cmd.Flags().StringArray("file", nil, "local file to upload; repeat for several")
	cmd.Flags().String("comment", "", "upload note stored with the attachment")
	cmd.Flags().Bool("minor", false, "mark the upload as a minor version")
	dryRunFlag(cmd)
	return cmd
}

// uploadRow reports one uploaded file; a version above one means the name already existed.
type uploadRow struct {
	file confluence.Attachment
}

// text is the contract line.
func (r uploadRow) text() string {
	return fmt.Sprintf("name=%s id=%s version=%d new_version=%t",
		r.file.Name, r.file.ID, r.file.Version, r.file.Version > 1)
}

// fields is the same row in the JSON shape.
func (r uploadRow) fields() map[string]any {
	return map[string]any{
		"name": r.file.Name, "id": r.file.ID,
		"version": r.file.Version, "new_version": r.file.Version > 1,
	}
}

// runAttachmentUpload sends one request per file, or one preview per file with --dry-run.
func runAttachmentUpload(cmd *cobra.Command, args []string) error {
	paths, err := uploadFiles(cmd)
	if err != nil {
		return err
	}
	ref, err := referenceOf(cmd, args)
	if err != nil {
		return err
	}
	client, err := writeClient(cmd)
	if err != nil {
		return err
	}
	page, err := fetchRef(cmd, client, ref)
	if err != nil {
		return err
	}
	if client.DryRunEnabled() {
		return previewUploads(cmd, client, page.ID, paths)
	}
	return uploadEach(cmd, client, page.ID, paths)
}

// previewUploads prints one DryRun per file and sends nothing.
func previewUploads(cmd *cobra.Command, client *confluence.Client, pageID string, paths []string) error {
	comment, _ := cmd.Flags().GetString("comment")
	minor, _ := cmd.Flags().GetBool("minor")
	opts := optionsOf(cmd)
	for _, path := range paths {
		dry, err := client.UploadDry(cmd.Context(), pageID, path, comment, minor)
		if err != nil {
			return err
		}
		if err := emitDryRun(cmd, dry, opts); err != nil {
			return err
		}
	}
	return nil
}

// uploadEach sends one request per file and reports every result.
func uploadEach(cmd *cobra.Command, client *confluence.Client, pageID string, paths []string) error {
	comment, _ := cmd.Flags().GetString("comment")
	minor, _ := cmd.Flags().GetBool("minor")
	lines := make([]string, 0, len(paths))
	rows := make([]map[string]any, 0, len(paths))
	for _, path := range paths {
		file, err := client.Upload(cmd.Context(), pageID, path, comment, minor)
		if err != nil {
			return err
		}
		row := uploadRow{file: *file}
		lines = append(lines, row.text())
		rows = append(rows, row.fields())
	}
	return emitModels(cmd, strings.Join(lines, "\n"), rows, optionsOf(cmd))
}

// uploadFiles reads --file and refuses a missing path before any request is built.
func uploadFiles(cmd *cobra.Command) ([]string, error) {
	paths, _ := cmd.Flags().GetStringArray("file")
	if len(paths) == 0 {
		return nil, errs.New(errs.Usage, "no --file given").WithHint("pass --file for each file to upload")
	}
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, errs.Wrap(errs.Usage, err, "read %s", path)
		}
		if info.IsDir() {
			return nil, errs.New(errs.Usage, "%s is a directory", path).WithHint("pass a regular file")
		}
	}
	return paths, nil
}

// newAttachmentDeleteCmd removes one attachment behind --force.
func newAttachmentDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <page-ref> <attachment-id> --force",
		Short: "delete an attachment; requires --force",
		Long: "Delete one attachment. The API addresses it through its page, so pass the page " +
			"reference first and the attachment id second. A delete is not recoverable: --force " +
			"is required, and --force --dry-run only previews the DELETE.",
		Args: usageArgs(cobra.ExactArgs(2)),
		RunE: runAttachmentDelete,
	}
	cmd.Flags().Bool("force", false, "confirm the delete")
	dryRunFlag(cmd)
	return cmd
}

// runAttachmentDelete refuses without --force before any request, then deletes the file.
func runAttachmentDelete(cmd *cobra.Command, args []string) error {
	if force, _ := cmd.Flags().GetBool("force"); !force {
		return errs.New(errs.Usage, "refusing to delete attachment %s", args[1]).
			WithHint("rerun with --force, or with --force --dry-run to preview")
	}
	ref, err := pageref.Parse(args[0])
	if err != nil {
		return err
	}
	page, client, err := resolveWrite(cmd, ref)
	if err != nil {
		return err
	}
	previewed, err := previewWrite(cmd, client, func() (*confluence.DryRun, error) {
		return client.DeleteAttachmentDry(cmd.Context(), page.ID, args[1])
	})
	if previewed || err != nil {
		return err
	}
	if err := client.DeleteAttachment(cmd.Context(), page.ID, args[1]); err != nil {
		return err
	}
	return emit(cmd, output.Payload{
		Text:   fmt.Sprintf("deleted id=%s\n", args[1]),
		Fields: map[string]any{"id": args[1], "page_id": page.ID},
	}, optionsOf(cmd))
}
