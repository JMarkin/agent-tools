package fetch

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// githubAccept asks the interface for its documented JSON form.
const githubAccept = "application/vnd.github+json"

// githubRepo is the repository record the root document quotes.
type githubRepo struct {
	DefaultBranch string `json:"default_branch"`
	Description   string `json:"description"`
	Private       bool   `json:"private"`
}

// githubCommit is a resolved revision.
type githubCommit struct {
	SHA string `json:"sha"`
}

// githubRef is one ref of the git-refs interface, with the object it names.
type githubRef struct {
	Ref    string `json:"ref"`
	Object struct {
		SHA  string `json:"sha"`
		Type string `json:"type"`
	} `json:"object"`
}

// githubEntry is one contents entry: a file, a directory, a symlink or a
// submodule. The interface answers a single entry as an object and a directory
// as an array, so both shapes decode into this type.
type githubEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

// readJSON performs one interface request and decodes its body, naming the kind
// that answered so a broken body never blames a sibling kind.
func readJSON[T any](ctx context.Context, get Get, kind Kind, raw, accept string) (T, error) {
	var zero T
	u := parseURL(raw)
	resp, err := get(ctx, u, accept)
	if err != nil {
		return zero, err
	}
	value, err := decodeJSON[T](resp.Body)
	if err != nil {
		return zero, errs.Wrap(errs.Unreadable, err, "%s: %s answered no readable JSON", kind, shapeOf(u))
	}
	return value, nil
}

// decodeJSON decodes one JSON body.
func decodeJSON[T any](body []byte) (T, error) {
	var value T
	if len(body) == 0 {
		return value, errs.New(errs.Unreadable, "empty body")
	}
	if err := json.Unmarshal(body, &value); err != nil {
		return value, errs.Wrap(errs.Unreadable, err, "bad JSON")
	}
	return value, nil
}

// decodeContents accepts either shape of a contents answer.
func decodeContents(body []byte) ([]githubEntry, error) {
	trimmed := strings.TrimSpace(string(body))
	if strings.HasPrefix(trimmed, "[") {
		entries, err := decodeJSON[[]githubEntry](body)
		if err != nil {
			return nil, err
		}
		return entries, nil
	}
	entry, err := decodeJSON[githubEntry](body)
	if err != nil {
		return nil, err
	}
	return []githubEntry{entry}, nil
}

// kindOf reports what a contents answer is: one file, or a directory listing.
func kindOf(entries []githubEntry) string {
	if len(entries) == 1 && entries[0].Type == "file" {
		return "file"
	}
	return "directory"
}

// readmeName picks the README of a listing, the first of the documented names.
func readmeName(entries []githubEntry) (string, bool) {
	for _, want := range []string{"readme.md", "readme.markdown", "readme.rst", "readme.txt", "readme"} {
		for _, entry := range entries {
			if strings.EqualFold(entry.Name, want) {
				return entry.Name, true
			}
		}
	}
	return "", false
}

// fileDocument renders one file as a single fenced block of its own bytes.
func fileDocument(link Link, rev Revision, filePath string, body []byte) content.Document {
	markdown := fenceFile(filePath, string(body))
	return content.Document{
		Title:        link.Project + "/" + filePath,
		SiteName:     "GitHub",
		Provider:     "github",
		Markdown:     markdown,
		SourceMarkup: body,
		Meta:         githubMeta(link, rev, filePath, ShapeFile),
	}
}

// fenceFile wraps file bytes in a fence long enough to hold their own fences.
func fenceFile(filePath, body string) string {
	fence := strings.Repeat("`", maxFence(body)+1)
	if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return fence + languageOf(filePath) + "\n" + body + fence
}

// maxFence returns the longest backtick run in a body, capped so a pathological
// file cannot grow the fence without bound.
func maxFence(body string) int {
	longest, run := 0, 0
	for _, r := range body {
		if r != '`' {
			run = 0
			continue
		}
		run++
		if run > longest {
			longest = run
		}
	}
	if longest < 2 {
		return 2
	}
	return longest
}

// languages maps a file extension to a fence info string.
var languages = map[string]string{
	".c": "c", ".cc": "cpp", ".cpp": "cpp", ".cs": "csharp", ".css": "css",
	".ex": "elixir", ".exs": "elixir", ".go": "go", ".h": "c", ".hpp": "cpp",
	".hs": "haskell", ".html": "html", ".java": "java", ".js": "javascript",
	".json": "json", ".kt": "kotlin", ".lua": "lua", ".md": "markdown",
	".nix": "nix", ".php": "php", ".pl": "perl", ".proto": "protobuf",
	".py": "python", ".rb": "ruby", ".rs": "rust", ".scala": "scala",
	".sh": "bash", ".sql": "sql", ".swift": "swift", ".tf": "hcl", ".toml": "toml",
	".ts": "typescript", ".tsx": "tsx", ".jsx": "jsx", ".vue": "vue", ".xml": "xml",
	".yaml": "yaml", ".yml": "yaml", ".zig": "zig", ".mod": "go.mod",
}

// languageOf returns the fence info string the path implies.
func languageOf(filePath string) string {
	if ext := strings.ToLower(path.Ext(filePath)); ext != "" {
		if lang, ok := languages[ext]; ok {
			return lang
		}
	}
	return ""
}

// listingDocument renders a directory as a table of entries.
func listingDocument(link Link, rev Revision, dirPath string, entries []githubEntry) content.Document {
	markdown := "# " + link.Project + "\n\n"
	markdown += "Path: `" + displayPath(dirPath) + "` · Ref: `" + rev.Ref + "` · Commit: `" + rev.Commit + "`\n\n"
	markdown += entryTable(entries)
	return content.Document{
		Title:        link.Project + "/" + displayPath(dirPath),
		SiteName:     "GitHub",
		Provider:     "github",
		Markdown:     markdown,
		Meta:         githubMeta(link, rev, dirPath, ShapeTree),
		SourceMarkup: []byte(markdown),
	}
}

// rootDocument renders the repository root: description, revision, listing and README.
func rootDocument(link Link, rev Revision, repo githubRepo, entries []githubEntry, readme string) content.Document {
	markdown := "# " + link.Project + "\n\n"
	if description := strings.TrimSpace(repo.Description); description != "" {
		markdown += description + "\n\n"
	}
	if repo.Private {
		markdown += "Visibility: private\n\n"
	}
	// Only a link that named no ref knows the repository's default branch.
	branch := ""
	if rev.Default {
		branch = rev.Ref
	}
	markdown += "Default branch: `" + branch + "` · Commit: `" + rev.Commit + "`\n\n"
	markdown += entryTable(entries)
	if body := strings.TrimSpace(readme); body != "" {
		markdown += "\n## README\n\n" + body + "\n"
	}
	return content.Document{
		Title:        link.Project,
		SiteName:     "GitHub",
		Provider:     "github",
		Markdown:     markdown,
		Meta:         githubMeta(link, rev, "", ShapeRoot),
		SourceMarkup: []byte(markdown),
	}
}

// entryTable renders entries with directories first, then files by name.
func entryTable(entries []githubEntry) string {
	sorted := sortedEntries(entries)
	var b strings.Builder
	b.WriteString("| Name | Kind | Size |\n|------|------|------|\n")
	for _, entry := range sorted {
		name := entry.Name
		if entry.Type == "dir" {
			name += "/"
		}
		b.WriteString("| `" + name + "` | " + entryKind(entry) + " | " + entrySize(entry) + " |\n")
	}
	return b.String()
}

// entryKind names an entry kind the way an agent reads it.
func entryKind(entry githubEntry) string {
	switch entry.Type {
	case "dir":
		return "dir"
	case "submodule":
		return "submodule"
	case "symlink":
		return "symlink"
	default:
		return "file"
	}
}

// entrySize renders a size only where one exists.
func entrySize(entry githubEntry) string {
	if entry.Type != "file" || entry.Size <= 0 {
		return ""
	}
	return humanSize(entry.Size)
}

// humanSize renders bytes in the largest unit that keeps a fraction.
func humanSize(size int64) string {
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	value, exp := float64(size), 0
	for value >= unit && exp < 3 {
		value /= unit
		exp++
	}
	// The unit index is exp-1, and exp stays inside the suffix table by the loop
	// bound above.
	suffix := []string{"KB", "MB", "GB", "TB"}
	index := exp - 1
	if index < 0 {
		index = 0
	}
	if index >= len(suffix) {
		index = len(suffix) - 1
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", value), ".0") + " " + suffix[index]
}

// sortedEntries puts directories first, then submodules and files by name.
func sortedEntries(entries []githubEntry) []githubEntry {
	out := make([]githubEntry, len(entries))
	copy(out, entries)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && entryBefore(out[j], out[j-1]); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// entryBefore orders directories before files, then by name.
func entryBefore(a, b githubEntry) bool {
	if (a.Type == "dir") != (b.Type == "dir") {
		return a.Type == "dir"
	}
	return strings.ToLower(a.Name) < strings.ToLower(b.Name)
}

// displayPath renders the repository root as a single marker.
func displayPath(dirPath string) string {
	if strings.TrimSpace(dirPath) == "" {
		return "."
	}
	return dirPath
}

// githubMeta is the machine-readable identity of one document.
func githubMeta(link Link, rev Revision, filePath string, shape Shape) map[string]string {
	return map[string]string{
		"repo":   link.Project,
		"ref":    rev.Ref,
		"commit": rev.Commit,
		"path":   filePath,
		"kind":   shapeKind(shape),
	}
}

// shapeKind words a shape the way the meta always has, because agents read that
// word as a format contract: the seam's file shape is still a blob here.
func shapeKind(shape Shape) string {
	if shape == ShapeFile {
		return "blob"
	}
	return string(shape)
}
