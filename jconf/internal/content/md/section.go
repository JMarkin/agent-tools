package md

import (
	"bytes"
	"errors"
	"io"
	"strings"

	stdhtml "golang.org/x/net/html"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// Section is one top-level heading of a storage body and the body under it.
type Section struct {
	Heading string
	Level   int
	Start   int    // byte offset of the heading element
	End     int    // offset of the next heading with level <= this one, or len(body)
	Body    []byte // between the heading end tag and End, heading excluded
}

// Split divides a storage body at its top-level headings, in document order.
// It returns no sections when the body has none; bytes before the first heading
// belong to no section. A heading nested in a macro or layout is not a boundary.
func Split(body []byte) ([]Section, error) {
	heads, err := headings(body)
	if err != nil {
		return nil, err
	}
	if len(heads) == 0 {
		return nil, nil
	}
	out := make([]Section, len(heads))
	for i, h := range heads {
		end := len(body)
		for _, next := range heads[i+1:] {
			if next.level <= h.level {
				end = next.start
				break
			}
		}
		out[i] = Section{Heading: h.text, Level: h.level, Start: h.start, End: end, Body: body[h.contentAt:end]}
	}
	return out, nil
}

// heading is a heading found while scanning, before End is known.
type heading struct {
	text      string
	level     int
	start     int
	contentAt int // offset just past the heading end tag
}

// voidElements never take a closing tag, so they must not deepen the stack.
var voidElements = map[string]struct{}{
	"area": {}, "base": {}, "br": {}, "col": {}, "embed": {}, "hr": {},
	"img": {}, "input": {}, "link": {}, "meta": {}, "param": {}, "source": {},
	"track": {}, "wbr": {},
}

// headings scans the body for headings that sit at its top level.
// shortcut: only an open-element stack is tracked, so an unclosed <p> or <li>
// shields later headings; upgrade when real storage bodies show that.
func headings(body []byte) ([]heading, error) {
	s := &scanner{}
	z := stdhtml.NewTokenizer(bytes.NewReader(body))
	for {
		tt := z.Next()
		if tt == stdhtml.ErrorToken {
			if err := z.Err(); err != nil && !errors.Is(err, io.EOF) {
				return nil, errs.Wrap(errs.Failure, err, "scan storage headings")
			}
			s.finish()
			return s.out, nil
		}
		start := s.pos
		s.pos += len(z.Raw())
		rawName, _ := z.TagName()
		s.token(tt, string(rawName), start, z.Text())
	}
}

// scanner collects top-level headings and tracks which elements are still open.
type scanner struct {
	out   []heading
	cur   *heading
	stack []string
	pos   int
}

// token advances the scanner by one token; start is its byte offset.
func (s *scanner) token(tt stdhtml.TokenType, name string, start int, text []byte) {
	switch tt {
	case stdhtml.TextToken:
		if s.cur != nil {
			s.cur.text += string(text)
		}
	case stdhtml.StartTagToken:
		s.open(name, start, false)
	case stdhtml.SelfClosingTagToken:
		s.open(name, start, true)
	case stdhtml.EndTagToken:
		s.close(name)
	}
}

// open records a start tag: a top-level heading begins a section, anything else nests.
func (s *scanner) open(name string, start int, selfClosing bool) {
	level, isHeading := headingLevel(name)
	if isHeading && len(s.stack) == 0 {
		s.cur = &heading{level: level, start: start, contentAt: s.pos}
		if selfClosing {
			s.flush()
			return
		}
		s.stack = append(s.stack, name)
		return
	}
	if selfClosing || void(name) {
		return
	}
	s.stack = append(s.stack, name)
}

// close records an end tag and ends the open heading once nothing wraps it.
func (s *scanner) close(name string) {
	s.stack = closeTag(s.stack, name)
	if s.cur != nil && len(s.stack) == 0 {
		s.flush()
	}
}

// flush appends the open heading with its text trimmed and content offset set.
func (s *scanner) flush() {
	s.cur.text = strings.TrimSpace(s.cur.text)
	s.cur.contentAt = s.pos
	s.out = append(s.out, *s.cur)
	s.cur = nil
}

// finish closes a heading left open by a truncated body.
func (s *scanner) finish() {
	if s.cur != nil {
		s.flush()
	}
}

// closeTag drops the innermost elements up to and including name.
func closeTag(stack []string, name string) []string {
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if top == name {
			return stack
		}
	}
	return stack
}

// headingLevel reports the level of an h1..h6 element.
func headingLevel(name string) (int, bool) {
	if len(name) != 2 || name[0] != 'h' || name[1] < '1' || name[1] > '6' {
		return 0, false
	}
	return int(name[1] - '0'), true
}

// void reports whether the element never takes a closing tag.
func void(name string) bool {
	_, ok := voidElements[name]
	return ok
}
