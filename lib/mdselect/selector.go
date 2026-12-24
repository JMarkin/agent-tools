package mdselect

import (
	"errors"
	"strconv"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/textselect"
)

type Selector struct {
	lines     *textselect.Range
	heading   string
	toc, seen bool
}

var errExclusive = errors.New("specify only one selection")

func (s *Selector) Lines(value string) error {
	if s.seen {
		return errExclusive
	}
	r, err := textselect.Parse(value)
	if err != nil {
		return err
	}
	s.lines, s.seen = &r, true
	return nil
}

func (s *Selector) Heading(value string) error {
	if s.seen {
		return errExclusive
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return errors.New("empty heading")
	}
	s.heading, s.seen = value, true
	return nil
}

func (s *Selector) TOC(value string) error {
	if s.seen {
		return errExclusive
	}
	enabled, err := strconv.ParseBool(value)
	if err != nil {
		return err
	}
	s.toc, s.seen = enabled, true
	return nil
}

func (s Selector) Outline() bool { return s.toc }

func (s Selector) UsesHeadings() bool { return s.toc || s.heading != "" }

func (s Selector) Active() bool { return s.UsesHeadings() || s.lines != nil }

func (s Selector) Apply(body string) (string, textselect.Span, error) {
	var span textselect.Span
	var err error
	switch {
	case s.toc:
		rows, index := headings(body)
		span.Total = len(index) - 1
		return renderOutline(rows), span, nil
	case s.lines != nil:
		span, err = s.lines.Resolve(body)
	case s.heading != "":
		span, err = Section(body, s.heading)
	default:
		return body, span, nil
	}
	if err != nil {
		return "", span, err
	}
	return body[span.Start:span.End], span, nil
}
