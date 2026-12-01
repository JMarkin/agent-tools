// Package dispatch routes a response body by content type.
package dispatch

import (
	"mime"
	"strings"
)

// Kind is the extraction path a body needs.
type Kind string

// The kinds the pipeline knows.
const (
	HTML  Kind = "html"
	JSON  Kind = "json"
	Plain Kind = "plain"
	PDF   Kind = "pdf"
	Raw   Kind = "raw"
)

// KindOf classifies a Content-Type header. An unknown type is raw.
func KindOf(contentType string) Kind {
	media, _, err := mime.ParseMediaType(strings.TrimSpace(contentType))
	if err != nil {
		media = strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	}
	switch {
	case media == "text/html", media == "application/xhtml+xml":
		return HTML
	case media == "application/json", strings.HasSuffix(media, "+json"):
		return JSON
	case media == "application/pdf":
		return PDF
	case strings.HasPrefix(media, "text/"):
		return Plain
	default:
		return Raw
	}
}

// IsMarkdown reports whether the server already sends markdown.
func IsMarkdown(contentType string) bool {
	media, _, err := mime.ParseMediaType(strings.TrimSpace(contentType))
	if err != nil {
		media = strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	}
	return media == "text/markdown" || media == "text/x-markdown"
}

// KindOfBody classifies a body when the server sent no usable content type.
func KindOfBody(body []byte) Kind {
	head := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(string(body), "\ufeff")))
	if trimmed := firstBytes(head, 512); trimmed != "" {
		head = trimmed
	}
	switch {
	case strings.HasPrefix(head, "<!doctype html"), strings.HasPrefix(head, "<html"), strings.HasPrefix(head, "<head"):
		return HTML
	case strings.HasPrefix(head, "{"), strings.HasPrefix(head, "["):
		return JSON
	case strings.HasPrefix(head, "%pdf"):
		return PDF
	case head == "":
		return Raw
	default:
		return Plain
	}
}

// firstBytes limits s to n bytes.
func firstBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
