// Package output renders one command result: cheap text by default, json for scripts.
package output

import (
	"encoding/json"
	"fmt"
	"io"
	"unicode/utf8"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// The formats an agent can ask for; text is the token-cheap default.
const (
	Text  = "text"
	JSON  = "json"
	JSONL = "jsonl"
)

// Payload is one command result: Text is the default rendering, Fields the
// structured one.
type Payload struct {
	Text   string
	Fields map[string]any
}

// Options select the format and the byte cap.
type Options struct {
	Format   string
	MaxBytes int // <= 0 means unlimited
}

// Info reports what went out, so the caller can warn an agent about a lossy read.
type Info struct {
	Bytes     int
	Tokens    int
	Truncated bool
}

// Render writes payload in the requested format, capped at Options.MaxBytes.
func Render(w io.Writer, payload Payload, opts Options) (Info, error) {
	raw, err := encode(payload, opts.Format)
	if err != nil {
		return Info{}, err
	}
	info := Info{Bytes: len(raw), Tokens: Tokens(string(raw))}
	if opts.MaxBytes > 0 && len(raw) > opts.MaxBytes {
		raw = truncate(raw, opts.MaxBytes)
		info = Info{Bytes: len(raw), Tokens: Tokens(string(raw)), Truncated: true}
	}
	if _, err := w.Write(raw); err != nil {
		return info, errs.Wrap(errs.Failure, err, "write output")
	}
	return info, nil
}

// Tokens estimates the model cost of text; the 4-bytes-per-token rule is enough here.
func Tokens(text string) int { return (len(text) + 3) / 4 }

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

// truncate cuts raw at a rune boundary and says how much was kept.
func truncate(raw []byte, limit int) []byte {
	note := fmt.Sprintf("\n[truncated: kept %d of %d bytes]\n", limit, len(raw))
	keep := limit - len(note)
	if keep < 0 {
		keep = 0
	}
	end := keep
	for end > 0 && !utf8.RuneStart(raw[end]) {
		end--
	}
	return append(raw[:end:end], note...)
}
