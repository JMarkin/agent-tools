package md

import (
	"bytes"
	"regexp"
	"sort"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// MarkdownToStorage renders Markdown as Confluence storage XHTML.
func MarkdownToStorage(md []byte) ([]byte, error) {
	storage, _, err := MarkdownToStorageWithDrops(md)
	return storage, err
}

// MarkdownToStorageWithDrops also names the storage elements the renderer can only escape:
// Markdown has no way to express an ac:*/ri:* element, so the caller reports them (D5).
func MarkdownToStorageWithDrops(md []byte) (storage []byte, dropped []string, err error) {
	r := goldmark.New(
		goldmark.WithExtensions(extension.Table),
		// Self-closing void tags and raw XHTML passthrough: storage is XML and needs both.
		goldmark.WithRendererOptions(html.WithXHTML(), html.WithUnsafe()),
	)
	var buf bytes.Buffer
	if err := r.Convert(md, &buf); err != nil {
		return nil, nil, errs.Wrap(errs.Failure, err, "convert markdown to storage")
	}
	return buf.Bytes(), storageElements(md), nil
}

// storageElement matches the ac:*/ri:* element name the renderer escapes into visible text.
var storageElement = regexp.MustCompile(`<((?:ac|ri):[A-Za-z][\w.-]*)`)

// storageElements lists the storage-only element names in a Markdown source, sorted.
func storageElements(source []byte) []string {
	seen := make(map[string]struct{})
	for _, match := range storageElement.FindAllSubmatch(source, -1) {
		seen[string(match[1])] = struct{}{}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
