package cli

import (
	"context"
	"os"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/convert"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mime"
)

func newAttachmentCmd() *cobra.Command {
	var to string
	cmd := &cobra.Command{
		Use:   "attachment ID FILE_NAME",
		Short: "Read one attachment as text, or write its raw bytes",
		Args:  cobra.ExactArgs(2),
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
			return a.attachment(ctx, args[0], args[1], to)
		},
	}
	cmd.Flags().StringVar(&to, "to", "", "write the raw bytes to this path")
	return cmd
}

func (a *app) attachment(ctx context.Context, id, fileName, to string) error {
	msg, err := a.resolveMessage(ctx, id)
	if err != nil {
		return err
	}
	pending, err := a.attachmentAnswer(ctx, msg, fileName)
	if err != nil {
		return err
	}
	if err := a.printAttachment(pending.meta, pending.payload, fileName, to); err != nil {
		return err
	}
	// The answer is out; remembering it must not cost the exit code (FR-012).
	if pending.save != nil {
		pending.save()
	}
	return nil
}

// pendingAttachment is one attachment ready to print plus the write it owes.
type pendingAttachment struct {
	meta    cache.Attachment
	payload []byte
	save    func()
}

// printAttachment prints one attachment answer; the cache write comes after it.
func (a *app) printAttachment(meta cache.Attachment, payload []byte, fileName, to string) error {
	if to != "" {
		if err := os.WriteFile(to, payload, 0o600); err != nil {
			return errs.Config("write %s: %v", to, err)
		}
		return a.printJSON(map[string]any{
			"file_name": fileName, "size": len(payload), "written_to": to,
		})
	}
	text, reason := convert.Attachment(payload, meta.ContentType, fileName)
	if reason != "" {
		return a.printJSON(map[string]any{
			"file_name": fileName, "size": len(payload),
			"content_type": meta.ContentType, "convertible": false, "reason": reason,
		})
	}
	return a.printJSON(map[string]any{
		"file_name": fileName, "size": len(payload),
		"content_type": meta.ContentType, "convertible": true, "text": text,
	})
}

// attachmentAnswer serves the cached payload and falls back to the MIME part, so
// a first request downloads once and the second works offline. The write it owes
// the cache is returned, never performed here (FR-012).
func (a *app) attachmentAnswer(ctx context.Context, msg cache.Message,
	fileName string) (pendingAttachment, error) {
	meta, listed, err := a.attachmentMeta(ctx, msg, fileName)
	if err != nil {
		return pendingAttachment{}, err
	}
	if meta.Digest != "" {
		if payload, readErr := a.store.Payload(meta.Digest); readErr == nil {
			return pendingAttachment{meta: *meta, payload: payload}, nil
		}
	}
	payload, err := a.extractPayload(ctx, msg, fileName)
	if err != nil {
		return pendingAttachment{}, err
	}
	return pendingAttachment{meta: *meta, payload: payload,
		save: func() { a.saveAttachment(ctx, *meta, payload, listed) }}, nil
}

// attachmentMeta answers from the cached row and falls back to the MIME list,
// reporting the parts the fallback found so the caller can store them.
func (a *app) attachmentMeta(ctx context.Context, msg cache.Message,
	fileName string) (meta *cache.Attachment, listed []cache.Attachment, err error) {
	meta, err = a.store.Attachment(ctx, msg.ServerID, fileName)
	if err != nil || meta != nil {
		return meta, nil, err
	}
	if listed, err = a.mimeAttachments(ctx, msg); err != nil {
		return nil, nil, err
	}
	if meta = findAttachment(listed, fileName); meta == nil {
		return nil, nil, errs.NotFound("message %s has no attachment %q", msg.ShortID, fileName)
	}
	return meta, listed, nil
}

// findAttachment picks one part by file name.
func findAttachment(listed []cache.Attachment, fileName string) *cache.Attachment {
	for i := range listed {
		if listed[i].FileName == fileName {
			return &listed[i]
		}
	}
	return nil
}

// saveAttachment stores the parts a read just fetched; a busy cache costs a note.
func (a *app) saveAttachment(ctx context.Context, meta cache.Attachment,
	payload []byte, listed []cache.Attachment) {
	err := a.write(ctx, func(w *cache.Writer) error {
		for _, file := range listed {
			if err := w.PutAttachment(ctx, file); err != nil {
				return err
			}
		}
		digest, _, err := w.SavePayload(payload)
		if err != nil {
			return err
		}
		meta.Digest = digest
		meta.Kind = attachmentKind(meta.ContentType, meta.FileName)
		return w.PutAttachment(ctx, meta)
	})
	if err != nil {
		a.note("attachment %s not saved: %v", meta.FileName, err)
	}
}

// mimeAttachments reads or downloads the message and lists its parts.
func (a *app) mimeAttachments(ctx context.Context, msg cache.Message) ([]cache.Attachment, error) {
	raw, err := a.messageMIME(ctx, msg)
	if err != nil {
		return nil, err
	}
	parsed, err := mime.Parse(msg.ServerID, raw)
	if err != nil {
		return nil, errs.NotFound("cannot parse message %s: %v", msg.ShortID, err)
	}
	out := make([]cache.Attachment, 0, len(parsed.Attachments))
	for _, file := range parsed.Attachments {
		out = append(out, cache.Attachment{
			MessageID: msg.ServerID, FileName: file.FileName,
			ContentType: file.ContentType, Size: file.Size,
		})
	}
	return out, nil
}

func (a *app) extractPayload(ctx context.Context, msg cache.Message, fileName string) ([]byte, error) {
	raw, err := a.messageMIME(ctx, msg)
	if err != nil {
		return nil, err
	}
	payload, _, err := mime.Part(raw, fileName)
	if err != nil {
		return nil, errs.NotFound("attachment %q: %v", fileName, err)
	}
	return payload, nil
}

// messageMIME reads the cached raw message and downloads it only when missing.
func (a *app) messageMIME(ctx context.Context, msg cache.Message) ([]byte, error) {
	raw, err := a.store.MIME(ctx, msg.Folder, msg.ServerID)
	if err != nil {
		return nil, err
	}
	if raw != nil {
		return raw, nil
	}
	backend, err := a.requireBackend()
	if err != nil {
		return nil, errs.NotFound("attachment payload for %s is not cached", msg.ShortID)
	}
	raw, err = backend.FetchMIME(ctx, msg.Folder, msg.ServerID)
	if err != nil {
		return nil, err
	}
	if err := a.write(ctx, func(w *cache.Writer) error {
		return w.SetMIME(ctx, msg.Folder, msg.ServerID, raw)
	}); err != nil {
		// The bytes are in hand; a busy cache costs a note, not the answer.
		a.note("mime not saved: %v", err)
	}
	return raw, nil
}

func attachmentKind(contentType, fileName string) string {
	switch {
	case convert.IsText(contentType):
		return "text"
	case contentType == "application/pdf":
		return "pdf"
	case convert.Convertible(fileName):
		return "doc"
	default:
		return "binary"
	}
}
