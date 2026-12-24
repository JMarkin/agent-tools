package md

import (
	"html"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/textselect"
)

type Patch struct {
	Lines, OldText, Replacement string
}

type interval struct{ start, end int }

type candidate struct {
	storage, text, markdown interval
}

func unsafePatch() error {
	return errs.New(errs.Usage, "expected one lossless plain paragraph selection or unique literal match")
}

func (p Patch) Apply(source string) (string, error) {
	original, err := ConvertStorage([]byte(source), Options{})
	if err != nil {
		return "", err
	}
	target, err := p.target(original.Markdown)
	if err != nil {
		return "", err
	}
	spans, err := p.candidates(source)
	if err != nil {
		return "", err
	}
	if err := prove(source, original.Markdown, spans); err != nil {
		return "", err
	}
	selected, err := selection(source, original.Markdown, target, spans)
	if err != nil {
		return "", err
	}
	storage, expected, err := p.replacement()
	if err != nil {
		return "", err
	}
	result := source[:selected.start] + storage + source[selected.end:]
	rendered, err := ConvertStorage([]byte(result), Options{})
	if err != nil {
		return "", err
	}
	if rendered.Markdown != original.Markdown[:target.start]+expected+original.Markdown[target.end:] {
		return "", unsafePatch()
	}
	return result, nil
}

func (p Patch) target(markdown string) (interval, error) {
	if (p.Lines == "") == (p.OldText == "") || !utf8.ValidString(p.Replacement) {
		return interval{}, unsafePatch()
	}
	if p.Lines == "" {
		start := strings.Index(markdown, p.OldText)
		if start < 0 || start != strings.LastIndex(markdown, p.OldText) {
			return interval{}, unsafePatch()
		}
		return interval{start, start + len(p.OldText)}, nil
	}
	r, err := textselect.Parse(p.Lines)
	if err != nil {
		return interval{}, unsafePatch()
	}
	s, err := r.Resolve(markdown)
	if err != nil {
		return interval{}, unsafePatch()
	}
	part := strings.TrimSuffix(markdown[s.Start:s.End], "\n")
	return interval{s.Start, s.Start + len(part)}, nil
}

func (p Patch) replacement() (storage, expected string, err error) {
	literal := p.Lines == ""
	storage = html.EscapeString(p.Replacement)
	// The renderer escapes punctuation differently at word boundaries.
	fragment := "<p>X " + strings.Trim(storage, " ") + " X</p>"
	if !literal {
		converted, err := MarkdownToStorage([]byte(p.Replacement))
		if err != nil {
			return "", "", err
		}
		storage = string(converted)
		fragment = storage
	}
	rendered, err := ConvertStorage([]byte(fragment), Options{})
	if err != nil {
		return "", "", err
	}
	expected = rendered.Markdown
	if literal {
		core := strings.Trim(p.Replacement, " ")
		expected = p.Replacement
		if core != "" {
			escaped := strings.TrimSuffix(strings.TrimPrefix(rendered.Markdown, "X "), " X")
			expected = strings.Replace(expected, core, escaped, 1)
		}
	} else if expected == "" || len(rendered.Dropped) != 0 {
		return "", "", unsafePatch()
	}
	return storage, expected, nil
}

func (p Patch) candidates(source string) ([]candidate, error) {
	z := xhtml.NewTokenizer(strings.NewReader(source))
	// Code examples may contain closing tags that would pop the macro stack.
	z.AllowCDATA(true)
	var stack []string
	var spans []candidate
	var pos int
	for {
		kind := z.Next()
		start := pos
		pos += len(z.Raw())
		if kind == xhtml.ErrorToken {
			break
		}
		if strings.HasPrefix(source[start:pos], string(cdataOpen)) {
			continue
		}
		if kind == xhtml.TextToken && len(stack) == 1 && stack[0] == "p" {
			spans = p.appendCandidate(spans, source, interval{start, pos})
		}
		name, _ := z.TagName()
		var err error
		stack, err = patchStack(stack, kind, string(name))
		if err != nil {
			return nil, err
		}
	}
	if z.Err() != io.EOF || len(stack) != 0 {
		return nil, unsafePatch()
	}
	return spans, nil
}

func patchStack(stack []string, kind xhtml.TokenType, name string) ([]string, error) {
	switch {
	case kind == xhtml.StartTagToken && !void(name):
		return append(stack, name), nil
	case kind == xhtml.EndTagToken:
		if len(stack) == 0 || stack[len(stack)-1] != name {
			return nil, unsafePatch()
		}
		return stack[:len(stack)-1], nil
	}
	return stack, nil
}

func (p Patch) appendCandidate(spans []candidate, source string, text interval) []candidate {
	raw := source[text.start:text.end]
	if p.Lines != "" {
		if !strings.HasSuffix(source[:text.start], "<p>") || !strings.HasPrefix(source[text.end:], "</p>") || html.UnescapeString(raw) != raw {
			return spans
		}
		return append(spans, candidate{storage: interval{text.start - 3, text.end + 4}, text: text})
	}
	i := strings.Index(raw, p.OldText)
	if i < 0 || i != strings.LastIndex(raw, p.OldText) || html.UnescapeString(raw) != raw {
		return spans
	}
	hit := interval{text.start + i, text.start + i + len(p.OldText)}
	return append(spans, candidate{storage: hit, text: hit})
}

const boundary = "JconfPatchBoundary"

func marker(i int) string { return boundary + strconv.Itoa(i) + "Z" }

// Mark all candidates in one render so repeated paragraphs do not require quadratic work.
func prove(source, markdown string, spans []candidate) error {
	if len(spans) == 0 || strings.Contains(source, boundary) || strings.Contains(markdown, boundary) {
		return unsafePatch()
	}
	var marked strings.Builder
	pos := 0
	for i, s := range spans {
		marked.WriteString(source[pos:s.text.start])
		marked.WriteString(marker(2 * i))
		marked.WriteString(source[s.text.start:s.text.end])
		marked.WriteString(marker(2*i + 1))
		pos = s.text.end
	}
	marked.WriteString(source[pos:])
	rendered, err := ConvertStorage([]byte(marked.String()), Options{})
	if err != nil {
		return err
	}
	return verifyMarkers(source, markdown, rendered.Markdown, spans)
}

func verifyMarkers(source, markdown, rest string, spans []candidate) error {
	pos := 0
	for i, s := range spans {
		before, tail, ok := strings.Cut(rest, marker(2*i))
		if !ok || !strings.HasPrefix(markdown[pos:], before) {
			return unsafePatch()
		}
		pos += len(before)
		raw := source[s.text.start:s.text.end]
		if !strings.HasPrefix(markdown[pos:], raw) {
			return unsafePatch()
		}
		rest, ok = strings.CutPrefix(tail, raw+marker(2*i+1))
		if !ok {
			return unsafePatch()
		}
		spans[i].markdown = interval{pos, pos + len(raw)}
		pos += len(raw)
	}
	if rest != markdown[pos:] {
		return unsafePatch()
	}
	return nil
}

func selection(source, markdown string, target interval, spans []candidate) (interval, error) {
	var selected interval
	next := target.start
	for _, s := range spans {
		if s.markdown.start < next {
			continue
		}
		if s.markdown.start != next || s.markdown.end > target.end {
			break
		}
		if next == target.start {
			selected.start = s.storage.start
		} else if strings.TrimSpace(source[selected.end:s.storage.start]) != "" {
			break
		}
		selected.end = s.storage.end
		if s.markdown.end == target.end {
			return selected, nil
		}
		if !strings.HasPrefix(markdown[s.markdown.end:], "\n\n") {
			break
		}
		next = s.markdown.end + 2
	}
	return interval{}, unsafePatch()
}
