package md

import (
	"bytes"
	"regexp"
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
	stdhtml "golang.org/x/net/html"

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
	return fencesToCodeMacros(buf.Bytes()), storageElements(md), nil
}

// fencedCode matches the deterministic goldmark output for one fenced or indented
// code block: the body is entity-escaped and cannot nest markup.
var fencedCode = regexp.MustCompile(`(?s)<pre><code( class="language-([A-Za-z0-9_.+-]+)")?>(.*?)</code></pre>`)

// fencesToCodeMacros rewrites goldmark pre/code into Confluence code macros, so
// a page updated from Markdown keeps its code blocks editable in the editor.
func fencesToCodeMacros(storage []byte) []byte {
	return fencedCode.ReplaceAllFunc(storage, func(m []byte) []byte {
		sub := fencedCode.FindSubmatch(m)
		lang := ""
		if len(sub) > 2 {
			lang = string(sub[2])
		}
		langParam := ""
		if lang != "" {
			langParam = `<ac:parameter ac:name="language">` + lang + `</ac:parameter>`
		}
		// CDATA cannot hold ]]>; Confluence escapes it by splitting the section.
		body := strings.ReplaceAll(stdhtml.UnescapeString(string(sub[3])), "]]>", "]]]]><![CDATA[>")
		return []byte(`<ac:structured-macro ac:name="code">` + langParam +
			`<ac:plain-text-body><![CDATA[` + body + `]]></ac:plain-text-body></ac:structured-macro>`)
	})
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
