// Package output renders one command result: cheap text by default, json for scripts.
package output

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/textcap"
)

// The formats an agent can ask for; text is the token-cheap default.
const (
	Text  = "text"
	JSON  = "json"
	JSONL = "jsonl"
)

// truncatedKey is the document's own truncation notice: a sibling key rather
// than bytes appended after the document, which is what broke parsers.
const truncatedKey = "truncated"

// markerKey replaces a value too large to keep, carrying its original byte count.
const markerKey = "truncated_bytes"

// Payload is one command result: Text is the default rendering, Fields the
// structured one.
type Payload struct {
	Tags        []string
	Header      string
	RequirePath bool
	Text        string
	Fields      map[string]any
}

// Options select the format and the byte cap.
type Options struct {
	Format   string
	MaxBytes int // <= 0 means unlimited
}

// Info reports what went out, so the caller can warn an agent about a lossy read.
// Bytes counts the payload without the trailing newline and without any notice.
type Info struct {
	Bytes     int
	Tokens    int
	Truncated bool
}

// Render writes payload in the requested format, capped at Options.MaxBytes.
func Render(w io.Writer, payload Payload, opts Options) (Info, error) {
	if len(payload.Tags) > 0 {
		return renderPage(w, payload, opts)
	}
	limited := opts.MaxBytes > 0
	if limited && structured(opts.Format) && payload.Fields != nil {
		return renderStructured(w, payload.Fields, opts.MaxBytes)
	}
	raw, err := encode(payload, opts.Format)
	if err != nil {
		return Info{}, err
	}
	return renderRaw(w, raw, opts.MaxBytes, 0)
}

func renderRaw(w io.Writer, raw []byte, limit, required int) (Info, error) {
	info := Info{Bytes: len(raw), Tokens: textcap.Tokens(string(raw))}
	out := raw
	if limit > 0 && len(raw) > limit {
		body, note := truncate(raw, limit)
		if len(body) < required {
			return Info{}, errs.New(errs.Usage, "max-bytes cannot hold page status")
		}
		out = make([]byte, 0, len(body)+len(note))
		out = append(out, body...)
		out = append(out, note...)
		// Text has no document to describe, so the count is the payload we kept.
		info = Info{Bytes: len(body), Tokens: textcap.Tokens(string(out)), Truncated: true}
	}
	if _, err := w.Write(out); err != nil {
		return info, errs.Wrap(errs.Failure, err, "write output")
	}
	return info, nil
}

func renderPage(w io.Writer, p Payload, opts Options) (Info, error) {
	tags := p.Tags
	p.Tags = nil
	p.Fields = copyFields(p.Fields)
	p.Fields["tags"] = tags
	header := "tags=" + strings.Join(tags, " ") + "\n"
	p.Text = p.Header + header + p.Text
	raw, err := encode(p, opts.Format)
	if err != nil {
		return Info{}, err
	}
	if opts.MaxBytes <= 0 || len(raw) <= opts.MaxBytes {
		return Render(w, p, opts)
	}
	tags = append(append([]string{}, tags...), ":truncated")
	p.Fields["tags"] = tags
	if structured(opts.Format) {
		return limitedPageJSON(w, p, len(raw)-1, opts.MaxBytes)
	}
	status := "tags=" + strings.Join(tags, " ")
	if p.RequirePath {
		status += "\npath=" + p.Fields["path"].(string)
	}
	rest := strings.TrimPrefix(p.Text, p.Header+header)
	if p.RequirePath {
		rest = ""
	}
	p.Text = status + "\n" + p.Header + rest
	raw, err = encode(p, opts.Format)
	if err != nil {
		return Info{}, err
	}
	return renderRaw(w, raw, opts.MaxBytes, len(status))
}

func limitedPageJSON(w io.Writer, p Payload, original, budget int) (Info, error) {
	work := p.Fields
	for _, key := range []string{"body", "labels", "url", "parent", "space", "title", "updated", "path", "line_start", "line_end", "total_lines", "id", "version", ""} {
		if key == "path" && p.RequirePath {
			continue
		}
		if key != "" {
			delete(work, key)
		}
		doc := withNotice(work, original)
		if len(doc)+1 > budget {
			continue
		}
		if _, err := w.Write(append(doc, '\n')); err != nil {
			return Info{}, errs.Wrap(errs.Failure, err, "write output")
		}
		return Info{Bytes: len(doc), Tokens: textcap.Tokens(string(doc)), Truncated: true}, nil
	}
	return Info{}, errs.New(errs.Usage, "max-bytes cannot hold page status")
}

// renderStructured writes json or jsonl, trimming the document structurally so
// it stays parseable at every budget that can hold one.
func renderStructured(w io.Writer, fields map[string]any, budget int) (Info, error) {
	original, err := json.Marshal(fields)
	if err != nil {
		return Info{}, errs.Wrap(errs.Failure, err, "encode json")
	}
	doc, truncated := original, false
	if len(original)+1 > budget {
		doc, err = fit(fields, len(original), budget)
		if err != nil {
			return Info{}, err
		}
		truncated = true
	}
	out := make([]byte, 0, len(doc)+1)
	out = append(out, doc...)
	out = append(out, '\n')
	if _, err := w.Write(out); err != nil {
		return Info{}, errs.Wrap(errs.Failure, err, "write output")
	}
	return Info{Bytes: len(doc), Tokens: textcap.Tokens(string(out)), Truncated: truncated}, nil
}

// fit shrinks the document one step at a time until it fits with its notice,
// and fails with the smallest workable budget when nothing fits.
func fit(fields map[string]any, originalBytes, budget int) ([]byte, error) {
	work := copyFields(fields)
	for {
		doc := withNotice(work, originalBytes)
		if len(doc)+1 <= budget {
			return doc, nil
		}
		if !shrink(work) {
			smallest := len(withNotice(map[string]any{}, originalBytes)) + 1
			return nil, errs.New(errs.Usage, "max-bytes %d cannot hold a truncated document", budget).
				WithHint("use at least %d bytes", smallest)
		}
	}
}

// withNotice marshals work with the truncation key, resolving the count that
// describes the document it is written into.
func withNotice(work map[string]any, originalBytes int) []byte {
	doc := copyFields(work)
	kept := 0
	raw := marshal(doc, kept, originalBytes)
	for i := 0; i < 4 && len(raw) != kept; i++ {
		kept = len(raw)
		raw = marshal(doc, kept, originalBytes)
	}
	return raw
}

// marshal renders doc plus the truncation key; impossible to fail on our values,
// so a marshaling error falls back to an empty document.
func marshal(doc map[string]any, kept, originalBytes int) []byte {
	doc[truncatedKey] = map[string]any{"kept_bytes": kept, "original_bytes": originalBytes}
	raw, err := json.Marshal(doc)
	if err != nil {
		return []byte("{}")
	}
	return raw
}

// shrink applies one reduction step and reports whether anything changed: the
// longest array loses its tail, then the longest string becomes a marker, then
// the last top-level key goes.
func shrink(doc map[string]any) bool {
	if dropArrayTail(doc) {
		return true
	}
	if markLongestString(doc) {
		return true
	}
	return dropLastKey(doc)
}

// dropArrayTail removes the last element of the longest array value.
func dropArrayTail(doc map[string]any) bool {
	key, items := longestArray(doc)
	if key == "" {
		return false
	}
	doc[key] = items[:len(items)-1]
	return true
}

// longestArray finds the array value with the most elements.
func longestArray(doc map[string]any) (key string, items []any) {
	best, bestLen := "", 1
	for key, value := range doc {
		items, ok := value.([]any)
		if !ok || len(items) < bestLen {
			continue
		}
		best, bestLen = key, len(items)
	}
	return best, asSlice(doc[best])
}

// asSlice reads a value as an element slice without inventing one.
func asSlice(value any) []any {
	items, _ := value.([]any)
	return items
}

// markLongestString replaces the longest string value with a marker carrying its
// byte count, so the caller still sees which field was cut and how much it held.
func markLongestString(doc map[string]any) bool {
	key := longestString(doc)
	if key == "" {
		return false
	}
	doc[key] = map[string]any{markerKey: len(doc[key].(string))}
	return true
}

// longestString finds the key of the longest string value.
func longestString(doc map[string]any) string {
	best, bestLen := "", 0
	for key, value := range doc {
		text, ok := value.(string)
		if !ok || len(text) <= bestLen {
			continue
		}
		best, bestLen = key, len(text)
	}
	return best
}

// dropLastKey removes the alphabetically last top-level key.
func dropLastKey(doc map[string]any) bool {
	if len(doc) == 0 {
		return false
	}
	keys := make([]string, 0, len(doc))
	for key := range doc {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	delete(doc, keys[len(keys)-1])
	return true
}

// copyFields copies the top level so trimming never mutates the caller's payload.
func copyFields(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields)+1)
	for key, value := range fields {
		out[key] = value
	}
	return out
}

// structured reports whether the format is a document format.
func structured(format string) bool {
	return format == JSON || format == JSONL
}

// encode picks the rendering; text ends with exactly one newline.
func encode(payload Payload, format string) ([]byte, error) {
	switch format {
	case Text:
		if payload.Text == "" {
			return nil, nil
		}
		if payload.Text[len(payload.Text)-1] != '\n' {
			return []byte(payload.Text + "\n"), nil
		}
		return []byte(payload.Text), nil
	case JSON, JSONL:
		if payload.Fields == nil {
			return nil, nil
		}
		raw, err := json.Marshal(payload.Fields)
		if err != nil {
			return nil, errs.Wrap(errs.Failure, err, "encode json")
		}
		return append(raw, '\n'), nil
	}
	return nil, CheckFormat(format)
}

// CheckFormat rejects an unknown format before a command does any work.
func CheckFormat(format string) error {
	switch format {
	case Text, JSON, JSONL:
		return nil
	}
	return errs.New(errs.Usage, "unknown format %q", format).WithHint("use text, json or jsonl")
}

// truncate cuts raw at a rune boundary and reports the payload kept and the note
// that describes it; the note's own bytes are never part of the count.
func truncate(raw []byte, limit int) (body, note []byte) {
	allowance := limit - len(noteOf(len(raw), len(raw)))
	if allowance <= 0 { // the note alone fills the cap; a zero allowance is no cap
		return nil, noteOf(0, len(raw))
	}
	kept, _ := textcap.Cut(string(raw), allowance)
	return []byte(kept), noteOf(len(kept), len(raw))
}

// noteOf states how much of total survived the cap.
func noteOf(kept, total int) []byte {
	return []byte(fmt.Sprintf("\n[truncated: kept %d of %d bytes]\n", kept, total))
}
