package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/format"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mime"
)

// defaultBodyBytes keeps a body inside a useful slice of agent context.
const defaultBodyBytes = 4000

type readFlags struct {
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
	var fetched []byte
	if msg.BodyText == "" {
		msg, fetched = a.fillBody(ctx, msg)
	}
	files, err := a.messageAttachments(ctx, msg, flags.noAttachments)
	if err != nil {
		return err
	}
	body, truncated := cut(msg.BodyText, flags.bodyBytes)
	warning := ""
	if msg.BodyText == "" {
		warning = "body not cached"
	}
	if a.format == formatText {
		a.print(format.Message{
			Row:         row(msg),
			Recipients:  msg.Recipients,
			Body:        body,
			Attachments: attachmentLabels(files),
		}.Text() + "\n")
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

// fillBody fetches the message when it is missing from the cache and returns the
// raw bytes the caller may remember afterwards; offline it answers headers only,
// because a cached listing beats an error.
func (a *app) fillBody(ctx context.Context, msg cache.Message) (filled cache.Message, raw []byte) {
	backend, err := a.requireBackend()
	if err != nil {
		a.note("body not cached")
		return msg, nil
	}
	raw, err = backend.FetchMIME(ctx, msg.Folder, msg.ServerID)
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

// cut trims a body to the byte cap without splitting a rune.
func cut(body string, limit int) (string, bool) {
	if limit <= 0 || len(body) <= limit {
		return body, false
	}
	trimmed := body[:limit]
	for trimmed != "" && !isRuneStart(trimmed[len(trimmed)-1]) {
		trimmed = trimmed[:len(trimmed)-1]
	}
	return trimmed, true
}

func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }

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
