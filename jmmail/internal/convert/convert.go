// Package convert turns HTML bodies and attachments into plain text for agents.
package convert

import (
	"os"
	"os/exec"
	"strings"

	"github.com/k3a/html2text"
)

// HTMLToText renders HTML as plain text without links or images.
func HTMLToText(html string) string {
	return strings.TrimSpace(html2text.HTML2Text(html))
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
