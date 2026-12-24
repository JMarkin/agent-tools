package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mime"
	liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/textcap"
)

func (f *readFlags) needsHTML(msg cache.Message) bool {
	return msg.Converted && f.selection.UsesHeadings()
}

func (f *readFlags) cached(msg cache.Message) bool {
	return msg.BodyText != "" && (!f.needsHTML(msg) || len(msg.MIME) > 0)
}

func (f *readFlags) selectBody(msg cache.Message) (string, error) {
	body := msg.BodyText
	if f.needsHTML(msg) {
		parsed, err := mime.ParseHeadings(msg.ServerID, msg.MIME)
		if err != nil || !parsed.Converted {
			return "", errs.NotFound("HTML message unavailable")
		}
		body = parsed.BodyText
	}
	selected, _, err := f.selection.Apply(body)
	if err != nil {
		return "", liberrs.Wrap(liberrs.Usage, err, "invalid body selection")
	}
	return selected, nil
}

func (a *app) printSelected(ctx context.Context, msg cache.Message, flags *readFlags) error {
	selected, err := flags.selectBody(msg)
	if err != nil {
		return err
	}
	limit, err := budget()
	if err != nil {
		return err
	}
	files, err := a.messageAttachments(ctx, msg, flags.noAttachments)
	if err != nil {
		return err
	}
	view := readView{msg: msg, files: files, format: a.format, selected: selected}
	payload, size, err := view.fit(flags.bodyBytes, limit)
	if err != nil {
		return err
	}
	n, err := a.stdout.Write(payload)
	if err == nil && n != len(payload) {
		err = io.ErrShortWrite
	}
	if err != nil {
		return liberrs.Wrap(liberrs.Failure, err, "write selected message")
	}
	a.readNotes(msg, size < len(view.selected), size)
	return nil
}

type readView struct {
	msg      cache.Message
	files    []cache.Attachment
	format   string
	selected string
}

func (v readView) encode(body string) ([]byte, error) {
	if v.format == formatText {
		return []byte(readText(v.msg, v.files, body)), nil
	}
	data, err := json.Marshal(map[string]any{
		"message":     readFields(v.msg, body, len(body) < len(v.selected)),
		"attachments": v.files,
		"warning":     "",
	})
	if err != nil {
		return nil, fmt.Errorf("encode json: %w", err)
	}
	return append(data, '\n'), nil
}

func (v readView) fit(bodyLimit, limit int) (payload []byte, size int, err error) {
	body, _ := textcap.Cut(v.selected, bodyLimit)
	data, err := v.encode(body)
	if err != nil || limit == 0 || len(data) <= limit {
		return data, len(body), err
	}
	// Only shorter prefixes remain, so the truncation flag stays fixed during the search.
	best, err := v.encode("")
	if err != nil {
		return nil, 0, err
	}
	if len(best) > limit {
		return nil, 0, errs.Config("JMMMAIL_BUDGET too small for message metadata")
	}
	for low, high := 1, len(body)-1; low <= high; {
		mid := low + (high-low)/2
		prefix, _ := textcap.Cut(body, mid)
		candidate, err := v.encode(prefix)
		if err != nil {
			return nil, 0, err
		}
		if len(candidate) > limit {
			high = mid - 1
			continue
		}
		best, size = candidate, len(prefix)
		low = mid + 1
	}
	return best, size, nil
}
