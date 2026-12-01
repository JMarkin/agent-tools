package embedded

import (
	"encoding/json"
	"slices"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
)

// minBlock is the shortest string worth treating as page text.
const minBlock = 200

// maxDepth caps the JSON walk so a hostile page cannot exhaust the stack.
const maxDepth = 64

// articleTypes are the schema.org types that carry an article body.
var articleTypes = map[string]bool{"article": true, "newsarticle": true, "blogposting": true}

// textKeys are the JSON fields that hold page text.
var textKeys = map[string]bool{"content": true, "body": true, "text": true}

// decode parses one JSON document.
func decode(raw string) (any, bool) {
	var root any
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		return nil, false
	}
	return root, true
}

// fromJSONText mines a title and the long text fields of a JSON document.
func fromJSONText(raw string) (content.Document, bool) {
	root, ok := decode(raw)
	if !ok {
		return content.Document{}, false
	}
	var title string
	var blocks []string
	walkAny(root, func(m map[string]any) {
		if title == "" {
			title = firstString(m, "title", "headline")
		}
		for key, value := range m {
			s, ok := value.(string)
			if !ok || !textKeys[strings.ToLower(key)] {
				continue
			}
			if text := strings.TrimSpace(s); len(text) >= minBlock {
				blocks = append(blocks, text)
			}
		}
	})
	if len(blocks) == 0 {
		return content.Document{}, false
	}
	return content.Document{Title: title, Markdown: render(title, joinBlocks(blocks))}, true
}

// joinBlocks keeps the distinct blocks longest first, so the markdown does not
// depend on map order.
func joinBlocks(blocks []string) string {
	slices.SortFunc(blocks, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	return strings.Join(slices.Compact(blocks), "\n\n")
}

// walkAny calls fn for every object of the decoded JSON, depth first.
func walkAny(v any, fn func(map[string]any)) { walkDepth(v, fn, 0) }

// walkDepth is the recursion of walkAny.
func walkDepth(v any, fn func(map[string]any), depth int) {
	if depth > maxDepth {
		return
	}
	switch node := v.(type) {
	case map[string]any:
		fn(node)
		for _, child := range node {
			walkDepth(child, fn, depth+1)
		}
	case []any:
		for _, child := range node {
			walkDepth(child, fn, depth+1)
		}
	}
}

// isArticle reports whether the object is one of the schema.org article types.
func isArticle(m map[string]any) bool {
	switch typed := m["@type"].(type) {
	case string:
		return articleTypes[strings.ToLower(typed)]
	case []any:
		for _, item := range typed {
			if s, ok := item.(string); ok && articleTypes[strings.ToLower(s)] {
				return true
			}
		}
	}
	return false
}

// firstString returns the first non-empty string field of the given names.
func firstString(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if s, ok := m[key].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// authorName reads author.name from a string, an object or a list of objects.
func authorName(v any) string {
	switch author := v.(type) {
	case string:
		return strings.TrimSpace(author)
	case map[string]any:
		return firstString(author, "name")
	case []any:
		for _, item := range author {
			if name := authorName(item); name != "" {
				return name
			}
		}
	}
	return ""
}

// render turns a title and plain text into markdown.
func render(title, text string) string {
	var b strings.Builder
	if title != "" {
		b.WriteString("# " + title + "\n\n")
	}
	for _, para := range paragraphs(text) {
		b.WriteString(para)
		b.WriteString("\n\n")
	}
	return strings.TrimSpace(b.String())
}

// paragraphs splits the text into blank-line separated blocks, each folded to
// one line.
func paragraphs(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var out []string
	for _, block := range strings.Split(text, "\n\n") {
		fields := strings.Fields(block)
		if len(fields) == 0 {
			continue
		}
		out = append(out, strings.Join(fields, " "))
	}
	return out
}
