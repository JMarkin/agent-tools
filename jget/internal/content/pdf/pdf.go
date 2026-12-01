// Package pdf extracts text from a PDF body.
package pdf

import (
	"bytes"
	"strings"

	"github.com/ledongthuc/pdf"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Extractor turns PDF bytes into plain text.
type Extractor interface {
	Text(data []byte) (string, error)
}

// Default extracts text from the body with a pure-Go reader.
//
// shortcut: nixpkgs pdf-oxide ships CLI binaries only, no library or headers,
// so the pure-Go reader stays until a pdf_oxide derivation exists.
var Default Extractor = pureGo{}

// Text extracts a PDF body with the default extractor.
func Text(data []byte) (string, error) { return Default.Text(data) }

// pureGo reads text through ledongthuc/pdf.
type pureGo struct{}

// Text extracts the plain text of every page.
func (pureGo) Text(data []byte) (string, error) {
	reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", errs.Wrap(errs.Unreadable, err, "open pdf")
	}
	var out strings.Builder
	for i := 1; i <= reader.NumPage(); i++ {
		page := reader.Page(i)
		text, err := page.GetPlainText(nil)
		if err != nil {
			continue // a page that will not decode must not lose the others
		}
		out.WriteString(strings.TrimSpace(text))
		out.WriteString("\n\n")
	}
	if strings.TrimSpace(out.String()) == "" {
		return "", errs.New(errs.Unreadable, "pdf carries no extractable text")
	}
	return strings.TrimSpace(out.String()), nil
}
