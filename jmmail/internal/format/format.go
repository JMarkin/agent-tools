// Package format renders messages per the output contract agents parse.
package format

import (
	"strconv"
	"strings"
)

// Row is one header line. Column order is the contract documented in the agent skill.
type Row struct {
	ShortID string
	Date    string
	Unread  bool
	Sender  string
	Subject string
}

// Message is one full message rendered for reading.
type Message struct {
	Row
	Recipients  []string
	Body        string
	Attachments []string
}

// Lines renders rows one per line, stopping at maxBytes (<=0 means unlimited).
// The returned bool reports whether the budget cut the output.
func Lines(rows []Row, maxBytes int) (string, bool) {
	var b strings.Builder
	for i, row := range rows {
		line := row.line()
		if maxBytes > 0 && b.Len()+len(line)+1 > maxBytes {
			return trim(b.String()), i < len(rows)
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return trim(b.String()), false
}

func (r Row) line() string {
	flags := "[r]"
	if r.Unread {
		flags = "[u]"
	}
	return strings.Join([]string{r.ShortID, r.Date, flags, r.Sender, r.Subject}, " ")
}

// Text renders one message as a header block plus the body.
func (m Message) Text() string {
	var b strings.Builder
	b.WriteString("id: " + m.ShortID + "\n")
	b.WriteString("date: " + m.Date + "\n")
	b.WriteString("from: " + m.Sender + "\n")
	if len(m.Recipients) > 0 {
		b.WriteString("to: " + strings.Join(m.Recipients, ", ") + "\n")
	}
	b.WriteString("subject: " + m.Subject + "\n")
	if len(m.Attachments) > 0 {
		b.WriteString("attachments: " + strings.Join(m.Attachments, ", ") + "\n")
	}
	b.WriteString("\n" + m.Body + "\n")
	return trim(b.String())
}

// Budget reads JMMMAIL_BUDGET-style values: -1 or empty means unlimited.
func Budget(raw string) (int, bool) {
	if raw == "" || raw == "-1" {
		return 0, true
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < -1 {
		return 0, false
	}
	return value, true
}

func trim(text string) string {
	return strings.TrimRight(text, "\n")
}
