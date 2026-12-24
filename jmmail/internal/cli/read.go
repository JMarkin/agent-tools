package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/format"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mime"
	liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/mdselect"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/textcap"
)

// defaultBodyBytes keeps a body inside a useful slice of agent context.
const defaultBodyBytes = 4000

type readFlags struct {
	selection     mdselect.Selector
	folder        string
	bodyBytes     int
	noAttachments bool
}

func newReadCmd() *cobra.Command {
	flags := &readFlags{}

	cmd := &cobra.Command{
		Use:   "read ID",
		Short: "Read one message by short id or its unique prefix",
		Args:  cobra.ExactArgs(1),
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
			return a.read(ctx, args[0], flags)
		},
	}
	cmd.Flags().StringVar(&flags.folder, "folder", "", "restrict the lookup to one folder")
	cmd.Flags().IntVar(&flags.bodyBytes, "body-bytes", defaultBodyBytes, "body size cap in bytes")
	cmd.Flags().BoolVar(&flags.noAttachments, "no-attachments", false, "hide attachment metadata")
	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		if fe, ok := err.(interface{ GetFlag() *pflag.Flag }); ok {
			switch fe.GetFlag().Name {
			case "lines", "toc", "section":
				return liberrs.Wrap(liberrs.Usage, err, "invalid read selection")
			}
		}
		return err
	})
	cmd.Flags().Func("lines", "body lines: N, A:B, A: or :B", flags.selection.Lines)
	cmd.Flags().BoolFunc("toc", "list body headings and line ranges", flags.selection.TOC)
	cmd.Flags().Func("section", "select a unique heading and its descendants", flags.selection.Heading)
	addOutputFlags(cmd)
	return cmd
}

func (a *app) read(ctx context.Context, id string, flags *readFlags) error {
	msg, err := a.resolveMessage(ctx, id)
	if err != nil {
		return err
	}
	if flags.folder != "" && msg.Folder != flags.folder {
		return errs.NotFound("message %s is not in folder %q", msg.ShortID, flags.folder)
	}
	if flags.selection.Active() {
		return a.readSelected(ctx, msg, flags)
	}
	return a.readFull(ctx, msg, flags)
}

func (a *app) readFull(ctx context.Context, msg cache.Message, flags *readFlags) error {
	var fetched []byte
	if msg.BodyText == "" {
		msg, fetched = a.fillBody(ctx, msg)
	}
	files, err := a.messageAttachments(ctx, msg, flags.noAttachments)
	if err != nil {
		return err
	}
	body, truncated := textcap.Cut(msg.BodyText, flags.bodyBytes)
	warning := ""
	if msg.BodyText == "" {
		warning = "body not cached"
	}
	if a.format == formatText {
		a.print(readText(msg, files, body))
		a.readNotes(msg, truncated, flags.bodyBytes)
	} else if err := a.printJSON(map[string]any{"message": readFields(msg, body, truncated), "attachments": files, "warning": warning}); err != nil {
		return err
	}
	// The answer is out; remembering it must not cost the exit code (FR-012).
	if fetched != nil {
		a.saveBody(ctx, msg, fetched)
	}
	return nil
}

func readText(msg cache.Message, files []cache.Attachment, body string) string {
	return format.Message{Row: row(msg), Recipients: msg.Recipients, Body: body, Attachments: attachmentLabels(files)}.Text() + "\n"
}

func (a *app) readSelected(ctx context.Context, msg cache.Message, flags *readFlags) error {
	if flags.cached(msg) {
		return a.printSelected(ctx, msg, flags)
	}
	if a.syncMode == syncNever {
		return errs.NotFound("body not cached")
	}
	state, _, err := a.store.Folder(ctx, msg.Folder)
	if err != nil {
		return err
	}
	raw, err := a.fetchBodyMIME(ctx, msg, &state.Marker.UIDValidity)
	if err != nil {
		return err
	}
	parsed, err := mime.Parse(msg.ServerID, raw)
	if err != nil {
		return fmt.Errorf("body unreadable: %w", err)
	}
	if parsed.BodyText == "" {
		return errs.NotFound("empty message body")
	}
	msg.BodyText, msg.Converted, msg.MIME = parsed.BodyText, parsed.Converted, raw
	if err := a.printSelected(ctx, msg, flags); err != nil {
		return err
	}
	err = a.write(ctx, func(w *cache.Writer) error { return w.SetBodyMIME(ctx, msg, state.Marker.UIDValidity) })
	if err != nil {
		a.note("body not saved: %v", err)
	}
	return nil
}

func (a *app) fetchBodyMIME(ctx context.Context, msg cache.Message, epoch *uint32) ([]byte, error) {
	backend, err := a.requireBackend()
	if err != nil {
		return nil, err
	}
	if b, ok := backend.(interface {
		FetchMIMEAt(context.Context, string, string, uint32) ([]byte, error)
	}); ok && epoch != nil {
		return b.FetchMIMEAt(ctx, msg.Folder, msg.ServerID, *epoch)
	}
	return backend.FetchMIME(ctx, msg.Folder, msg.ServerID)
}

// fillBody fetches the message when it is missing from the cache and returns the
// raw bytes the caller may remember afterwards; offline it answers headers only,
// because a cached listing beats an error.
func (a *app) fillBody(ctx context.Context, msg cache.Message) (filled cache.Message, raw []byte) {
	raw, err := a.fetchBodyMIME(ctx, msg, nil)
	if err != nil {
		a.note("body not cached")
		return msg, nil
	}
	parsed, err := mime.Parse(msg.ServerID, raw)
	if err != nil {
		a.note("body unreadable: %v", err)
		return msg, nil
	}
	msg.BodyText, msg.Converted = parsed.BodyText, parsed.Converted
	return msg, raw
}

// saveBody caches a body the read already printed; a busy cache costs one note.
func (a *app) saveBody(ctx context.Context, msg cache.Message, raw []byte) {
	err := a.write(ctx, func(w *cache.Writer) error {
		if err := w.SetBody(ctx, msg.Folder, msg.ServerID, msg.BodyText, msg.Converted); err != nil {
			return err
		}
		return w.SetMIME(ctx, msg.Folder, msg.ServerID, raw)
	})
	if err != nil {
		a.note("body not saved: %v", err)
	}
}

func (a *app) readNotes(msg cache.Message, truncated bool, limit int) {
	if msg.Converted {
		a.note("body converted from html")
	}
	if truncated {
		a.note("body truncated (%d bytes)", limit)
	}
}

func (a *app) messageAttachments(ctx context.Context, msg cache.Message, hide bool) ([]cache.Attachment, error) {
	if hide {
		return nil, nil
	}
	return a.store.Attachments(ctx, msg.ServerID)
}

func attachmentLabels(files []cache.Attachment) []string {
	labels := make([]string, 0, len(files))
	for _, file := range files {
		labels = append(labels, fmt.Sprintf("%s (%s)", file.FileName, humanSize(int64(file.Size))))
	}
	return labels
}

func readFields(msg cache.Message, body string, truncated bool) map[string]any {
	entity := fields(msg)
	entity["recipients"] = msg.Recipients
	entity["body_text"] = body
	entity["converted"] = msg.Converted
	entity["truncated"] = truncated
	return entity
}

func humanSize(size int64) string {
	switch {
	case size >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(size)/(1<<20))
	case size >= 1<<10:
		return fmt.Sprintf("%.0f KiB", float64(size)/(1<<10))
	default:
		return fmt.Sprintf("%d B", size)
	}
}
