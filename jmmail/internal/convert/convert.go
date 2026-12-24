// Package convert turns HTML bodies and attachments into plain text for agents.
package convert

import (
	"os"
	"os/exec"
	"strings"

	"github.com/k3a/html2text"
	"golang.org/x/net/html"
)

// Mark explicit headings before the plain-text renderer removes tag names.
func HTMLWithHeadings(source string) string {
	z := html.NewTokenizer(strings.NewReader(source))
	var b strings.Builder
	for {
		kind := z.Next()
		b.Write(z.Raw())
		if kind == html.ErrorToken {
			break
		}
		if kind == html.StartTagToken {
			name, _ := z.TagName()
			if len(name) == 2 && name[0] == 'h' && name[1] >= '1' && name[1] <= '6' {
				writeHeading(&b, z, string(name))
			}
		}
	}
	return HTMLToText(b.String())
}

func writeHeading(out *strings.Builder, z *html.Tokenizer, tag string) {
	var inner strings.Builder
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			break
		}
		if kind == html.StartTagToken || kind == html.EndTagToken {
			name, _ := z.TagName()
			if kind == html.EndTagToken && string(name) == tag {
				break
			}
			// html2text substitutes the URL for the label unless we drop the anchor.
			if string(name) == "a" {
				continue
			}
		}
		inner.Write(z.Raw())
	}
	if HTMLToText(inner.String()) != "" {
		out.WriteString(strings.Repeat("#", int(tag[1]-'0')) + " ")
	}
	out.WriteString(inner.String())
	out.WriteString("</" + tag + ">")
}

// HTMLToText renders HTML as plain text without links or images.
func HTMLToText(source string) string {
	return strings.TrimSpace(html2text.HTML2Text(source))
}

// Attachment converts attachment bytes to text, or reports why it cannot.
func Attachment(data []byte, contentType, fileName string) (text, reason string) {
	lower := strings.ToLower(contentType)
	switch {
	case lower == "text/html":
		return HTMLToText(string(data)), ""
	case strings.HasPrefix(lower, "text/"):
		return strings.TrimSpace(string(data)), ""
	case lower == "application/pdf":
		return runConverter("pdftotext", []string{"-", "-"}, data)
	default:
		if format := pandocFormat(fileName); format != "" {
			return runConverter("pandoc", []string{"-f", format, "-t", "markdown"}, data)
		}
		return "", "not convertible: " + contentType
	}
}

func pandocFormat(fileName string) string {
	formats := map[string]string{
		".docx": "docx", ".doc": "doc", ".odt": "odt", ".rtf": "rtf",
		".md": "markdown", ".markdown": "markdown", ".html": "html", ".htm": "html",
	}
	dot := strings.LastIndex(fileName, ".")
	if dot < 0 {
		return ""
	}
	return formats[strings.ToLower(fileName[dot:])]
}

func runConverter(binary string, args []string, data []byte) (text, reason string) {
	if _, err := exec.LookPath(binary); err != nil {
		return "", "converter missing: " + binary
	}
	cmd := exec.Command(binary, args...) // #nosec G204 — binary and args are literals
	cmd.Stdin = strings.NewReader(string(data))
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", binary + " failed: " + err.Error()
	}
	return strings.TrimSpace(string(out)), ""
}
