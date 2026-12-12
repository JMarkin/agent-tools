package cli

import (
	"cmp"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

// embeddedDir holds the shipped catalog. The directory is embedded, not a *.sql glob, so
// the package compiles while it carries only NOTICE.
const embeddedDir = "recipes"

//go:embed recipes
var recipesFS embed.FS

// headerKeys are every key a recipe header may carry, in the order an error lists them.
var headerKeys = []string{"cost", "description", "engines", "min_version", "name", "requires", "source", "tags"}

// requiredKeys must appear in every header.
var requiredKeys = []string{"name", "engines", "description"}

// costClasses bound the cost key to the values the listing prints.
var costClasses = []string{"light", "medium", "heavy"}

// recipeName is the only shape a recipe name may take, so a name can never read as a flag
// or a path.
var recipeName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// origin is a recipe source; its numeric order is its precedence.
type origin uint8

const (
	originShipped origin = iota // embedded in the binary
	originUser                  // <user config dir>/recipes
	originProject               // ./.jmdb/recipes
)

// String renders the origin the way list and show print it.
func (o origin) String() string {
	switch o {
	case originShipped:
		return "shipped"
	case originUser:
		return "user"
	case originProject:
		return "project"
	}
	return "unknown"
}

// recipe is one header plus a single read-only statement.
type recipe struct {
	Name        string   // header name, equal to the file stem
	Engines     []string // "postgres" | "sqlite" | "clickhouse"
	Description string   // one line, no trailing period
	MinVersion  int      // 0 = no floor; server_version_num encoding (120000 = 12.0)
	Requires    []string // extension names; only with engines: postgres
	Cost        string   // "light" | "medium" | "heavy", default "light"
	Source      string   // provenance line, e.g. "dataegret/pg-utils sql/x.sql @<sha>, MIT"
	Tags        []string // free-form, informational in v1
	SQL         string   // body after the header block, trailing ';' kept
	Origin      origin   // shipped | user | project
	Path        string   // file path; empty for a shipped recipe
	Overrides   []origin // sources this entry shadowed, ascending precedence
}

// problem is one unusable file or directory. Loading never aborts on it.
type problem struct {
	Path   string // file path, or directory path for a directory-level failure
	Detail string // "line 4: unknown key ..."
}

// String renders the line every command prints to stderr.
func (p problem) String() string { return "recipe " + p.Path + ": " + p.Detail }

// catalog is the resolved set of recipes for one invocation.
type catalog struct {
	Recipes  map[string]recipe // by name, highest-precedence definition wins
	Problems []problem         // sorted by path
}

// add merges one source: a later source replaces an earlier one of the same name and
// records what it shadowed.
func (c *catalog) add(recipes map[string]recipe, problems []problem) {
	c.Problems = append(c.Problems, problems...)
	for name, r := range recipes {
		if prev, ok := c.Recipes[name]; ok {
			r.Overrides = append(slices.Clone(prev.Overrides), prev.Origin)
		}
		c.Recipes[name] = r
	}
}

// recipeDir is one on-disk recipe directory and the origin it stands for.
type recipeDir struct {
	Path   string
	Origin origin
}

// recipeDirs lists the on-disk recipe directories in ascending precedence. An
// unresolvable user directory is skipped: a directory that is not there is no problem.
func recipeDirs() []recipeDir {
	dirs := make([]recipeDir, 0, 2)
	if user, err := libconfig.UserDir(store.Tool); err == nil {
		dirs = append(dirs, recipeDir{Path: filepath.Join(user, "recipes"), Origin: originUser})
	}
	return append(dirs, recipeDir{Path: filepath.Join(store.Tool.Project, "recipes"), Origin: originProject})
}

// loadCatalog merges the embedded catalog, the user directory and the project directory
// in ascending precedence. Only a //go:embed failure could be fatal, and it is not one.
func loadCatalog() catalog {
	cat := catalog{Recipes: map[string]recipe{}}
	cat.add(loadFS(recipesFS, embeddedDir, "", originShipped))
	for _, dir := range recipeDirs() {
		cat.add(loadDir(dir.Path, dir.Origin))
	}
	slices.SortFunc(cat.Problems, func(a, b problem) int {
		if c := cmp.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		return cmp.Compare(a.Detail, b.Detail)
	})
	return cat
}

// loadDir reads one on-disk recipe directory; a missing directory is not a problem.
func loadDir(dir string, org origin) (map[string]recipe, []problem) {
	if dir == "" {
		return nil, nil
	}
	return loadFS(os.DirFS(dir), ".", dir, org)
}

// loadFS parses every *.sql file directly in dir, skipping subdirectories and other files
// such as NOTICE. display prefixes the reported paths and is empty for the embedded
// catalog, which has no file on disk.
func loadFS(fsys fs.FS, dir, display string, org origin) (map[string]recipe, []problem) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, []problem{{Path: display, Detail: err.Error()}}
	}
	recipes := make(map[string]recipe, len(entries))
	claimed := make(map[string]string, len(entries)) // recipe name -> file that claimed it
	var problems []problem
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".sql" {
			continue
		}
		shown := filepath.Join(display, entry.Name())
		r, err := parseFile(fsys, path.Join(dir, entry.Name()), strings.TrimSuffix(entry.Name(), ".sql"))
		if err != nil {
			problems = append(problems, problem{Path: shown, Detail: err.Error()})
			continue
		}
		r.Origin = org
		if org != originShipped {
			r.Path = shown
		}
		if first, dup := claimed[r.Name]; dup {
			delete(recipes, r.Name)
			problems = append(problems, problem{
				Path:   first,
				Detail: fmt.Sprintf("name %q is also defined in %s", r.Name, shown),
			})
			continue
		}
		claimed[r.Name] = shown
		recipes[r.Name] = r
	}
	return recipes, problems
}

// parseFile reads and parses one recipe file; stem is the file name without ".sql".
func parseFile(fsys fs.FS, file, stem string) (recipe, error) {
	data, err := fs.ReadFile(fsys, file)
	if err != nil {
		return recipe{}, err
	}
	return parseRecipe(stem, data)
}

// parseRecipe parses one recipe file. The header is validated first, so a file with both
// faults reports the header one: the file is unusable either way.
func parseRecipe(stem string, data []byte) (recipe, error) {
	header, body := splitRecipe(strings.ReplaceAll(string(data), "\r\n", "\n"))
	r, err := parseHeader(stem, header)
	if err != nil {
		return recipe{}, err
	}
	if !recipeName.MatchString(r.Name) {
		return recipe{}, fmt.Errorf("name %q must match %s", r.Name, recipeName)
	}
	if err := checkBody(body); err != nil {
		return recipe{}, err
	}
	r.SQL = body
	return r, nil
}

// headerLine is one "-- key: value" header line with its 1-based line number.
type headerLine struct {
	Line int
	Text string
}

// splitRecipe splits a file into its leading "--" header lines and the body. Blank lines
// inside the header are allowed, so the header runs to the last comment before code.
func splitRecipe(text string) (header []headerLine, body string) {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if !strings.HasPrefix(trimmed, "--") {
			return header, strings.TrimSpace(strings.Join(lines[i:], "\n"))
		}
		header = append(header, headerLine{Line: i + 1, Text: trimmed})
	}
	return header, ""
}

// parseHeader validates the header block: known keys only, no duplicates, the name equal
// to the file stem, and a version floor or extension list only for PostgreSQL.
func parseHeader(stem string, lines []headerLine) (recipe, error) {
	r := recipe{Cost: "light"}
	seen := make(map[string]headerLine, len(lines))
	for _, line := range lines {
		key, value, err := splitHeaderLine(line)
		if err != nil {
			return recipe{}, err
		}
		if seen[key].Line > 0 {
			return recipe{}, fmt.Errorf("line %d: duplicate key %q", line.Line, key)
		}
		seen[key] = line
		if err := assignHeader(&r, line, key, value); err != nil {
			return recipe{}, err
		}
	}
	if err := checkRequired(seen); err != nil {
		return recipe{}, err
	}
	if name := seen["name"]; r.Name != stem {
		return recipe{}, fmt.Errorf("line %d: name %q does not match file name %q", name.Line, r.Name, stem)
	}
	if err := checkPostgresOnly(&r, seen); err != nil {
		return recipe{}, err
	}
	return r, nil
}

// checkRequired names the first missing required key in header order.
func checkRequired(seen map[string]headerLine) error {
	for _, key := range requiredKeys {
		if seen[key].Line == 0 {
			return fmt.Errorf("missing required key %q", key)
		}
	}
	return nil
}

// checkPostgresOnly refuses a version floor or an extension list on another engine:
// only PostgreSQL has server_version_num and extensions.
func checkPostgresOnly(r *recipe, seen map[string]headerLine) error {
	postgres := len(r.Engines) == 1 && r.Engines[0] == "postgres"
	for _, key := range []string{"min_version", "requires"} {
		if line := seen[key]; line.Line > 0 && !postgres {
			return fmt.Errorf("line %d: %s needs engines: postgres", line.Line, key)
		}
	}
	return nil
}

// splitHeaderLine splits "-- key: value" into its key and its trimmed value.
func splitHeaderLine(line headerLine) (key, value string, err error) {
	key, value, ok := strings.Cut(strings.TrimPrefix(line.Text, "--"), ":")
	if !ok {
		return "", "", fmt.Errorf("line %d: want \"-- key: value\", got %q", line.Line, line.Text)
	}
	return strings.TrimSpace(key), strings.TrimSpace(value), nil
}

// assignHeader stores one header value, refusing an unknown key.
func assignHeader(r *recipe, line headerLine, key, value string) error {
	switch key {
	case "name":
		r.Name = value
	case "engines":
		r.Engines = commaList(value)
	case "description":
		r.Description = value
	case "requires":
		r.Requires = commaList(value)
	case "source":
		r.Source = value
	case "tags":
		r.Tags = commaList(value)
	case "min_version":
		return assignMinVersion(r, line, value)
	case "cost":
		return assignCost(r, line, value)
	default:
		return fmt.Errorf("line %d: unknown key %q (want one of %s)", line.Line, key, strings.Join(headerKeys, ", "))
	}
	return nil
}

// assignMinVersion stores the server_version_num floor the preflight compares against.
func assignMinVersion(r *recipe, line headerLine, value string) error {
	n, err := strconv.Atoi(value)
	if err != nil {
		return fmt.Errorf("line %d: min_version %q is not a number", line.Line, value)
	}
	r.MinVersion = n
	return nil
}

// assignCost bounds the cost key to the values the listing prints.
func assignCost(r *recipe, line headerLine, value string) error {
	if !slices.Contains(costClasses, value) {
		return fmt.Errorf("line %d: cost %q is not one of %s", line.Line, value, strings.Join(costClasses, ", "))
	}
	r.Cost = value
	return nil
}

// commaList splits a comma-separated header value into trimmed, non-empty items.
func commaList(value string) []string {
	var items []string
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}
