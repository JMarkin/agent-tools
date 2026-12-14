package output

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// WriteJSON writes one indented envelope.
func WriteJSON(w io.Writer, env Envelope) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(env)
}

// WriteJSONLines writes one compact envelope per line.
func WriteJSONLines(w io.Writer, envs []Envelope) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for _, env := range envs {
		if err := enc.Encode(env); err != nil {
			return err
		}
	}
	return nil
}

// WriteMarkdown writes the payload, optionally preceded by YAML front matter.
func WriteMarkdown(w io.Writer, env Envelope, meta bool) error {
	if meta {
		if _, err := io.WriteString(w, frontMatter(env)); err != nil {
			return err
		}
	}
	body := env.Markdown
	if _, err := io.WriteString(w, body); err != nil {
		return err
	}
	if !strings.HasSuffix(body, "\n") {
		_, err := io.WriteString(w, "\n")
		return err
	}
	return nil
}

// Color is a resolved --color value. It only ever affects stderr diagnostics.
type Color int

const (
	// ColorAuto emits ANSI only when the diagnostic stream is a terminal.
	ColorAuto Color = iota
	// ColorAlways emits ANSI on the diagnostic stream, terminal or not.
	ColorAlways
	// ColorNever emits no ANSI at all.
	ColorNever
)

// levelSGR holds the ANSI code of each documented level; a level without a code, and any
// unlisted level, stays plain. info prints only when verbose is on.
var levelSGR = map[string]string{"error": "31", "warn": "33", "info": ""}

// ParseColor maps the contract's --color values; an unknown value means auto.
func ParseColor(v string) Color {
	switch v {
	case "always":
		return ColorAlways
	case "never":
		return ColorNever
	default:
		return ColorAuto
	}
}

// Diagnostics writes the documented stderr lines. The payload stream is never colored.
type Diagnostics struct {
	w       io.Writer
	color   Color
	verbose bool
}

// NewDiagnostics binds the diagnostic stream to a --color value and --verbose.
func NewDiagnostics(w io.Writer, color string, verbose bool) Diagnostics {
	return Diagnostics{w: w, color: ParseColor(color), verbose: verbose}
}

// Notice writes one diagnostic line in the documented stderr format. Info lines
// appear only when verbose is on.
func (d Diagnostics) Notice(level, format string, args ...any) {
	if level == "info" && !d.verbose {
		return
	}
	fmt.Fprintf(d.w, "jget: %s: %s\n", d.levelWord(level), liberrs.Scrub(fmt.Sprintf(format, args...)))
}

// levelWord wraps the level in SGR when the mode allows ANSI on this stream.
func (d Diagnostics) levelWord(level string) string {
	code, ok := levelSGR[level]
	if !ok || code == "" || !d.ansi() {
		return level
	}
	return "\x1b[" + code + "m" + level + "\x1b[0m"
}

// ansi reports whether the mode allows ANSI on the diagnostic stream.
func (d Diagnostics) ansi() bool {
	if d.color != ColorAuto {
		return d.color == ColorAlways
	}
	f, ok := d.w.(*os.File)
	if !ok {
		return false
	}
	// A char device is close enough to a terminal and keeps the build cgo-free.
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// frontMatter renders the keys the contract pins, in a fixed order.
func frontMatter(env Envelope) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "url: %s\n", yamlString(env.URL))
	fmt.Fprintf(&b, "title: %s\n", yamlString(env.Title))
	if !env.FetchedAt.IsZero() {
		fmt.Fprintf(&b, "fetched_at: %s\n", yamlString(env.FetchedAt.Format("2006-01-02T15:04:05.000Z07:00")))
	}
	fmt.Fprintf(&b, "resolved_mode: %s\n", env.ResolvedMode)
	if env.Provider != "" {
		fmt.Fprintf(&b, "provider: %s\n", env.Provider)
	}
	fmt.Fprintf(&b, "tokens: %d\n", env.Tokens)
	fmt.Fprintf(&b, "truncated: %t\n", env.Truncated)
	b.WriteString("---\n\n")
	return b.String()
}

// yamlString quotes a value for the front matter block.
func yamlString(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
	return `"` + r.Replace(s) + `"`
}
