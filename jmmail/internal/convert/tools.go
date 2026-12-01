package convert

import (
	"os/exec"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
)

// IsText reports whether a content type is plain text or HTML.
func IsText(contentType string) bool {
	lower := strings.ToLower(contentType)
	return lower == "text/html" || strings.HasPrefix(lower, "text/")
}

// Convertible reports whether a converter can read this file name.
func Convertible(fileName string) bool { return pandocFormat(fileName) != "" }

// File converts bytes to text and returns the reason when it cannot.
func File(data []byte, contentType, fileName string) (text, reason string) {
	return Attachment(data, contentType, fileName)
}

// ConverterAvailable reports whether an external tool is installed.
func ConverterAvailable(binary string) bool {
	_, err := exec.LookPath(binary)
	return err == nil
}

// MissingConverter is the contract error for a body with no converter behind it.
func MissingConverter(binary string) error {
	return errs.Config("converter missing: %s", binary)
}
