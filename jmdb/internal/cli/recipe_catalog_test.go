package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// recipeText builds a file body from a header and one statement.
func recipeText(header, body string) []byte {
	return []byte(header + body)
}

// TestParseRecipeHeaderProblems pins the header grammar of contracts/recipe-file.md:
// known keys only, no duplicates, the name equal to the stem, and PostgreSQL-only
// version and extension requirements. Every fault names the line or the missing key.
func TestParseRecipeHeaderProblems(t *testing.T) {
	const okHead = "-- name: x\n-- engines: postgres\n-- description: something to check\n"
	for _, test := range []struct {
		name string
		stem string
		file string
		want string
	}{
		{
			name: "missing description",
			stem: "x",
			file: "-- name: x\n-- engines: postgres\nSELECT 1;\n",
			want: `missing required key "description"`,
		},
		{
			name: "missing engines",
			stem: "x",
			file: "-- name: x\n-- description: d\nSELECT 1;\n",
			want: `missing required key "engines"`,
		},
		{
			name: "no header at all",
			stem: "x",
			file: "SELECT 1;\n",
			want: `missing required key "name"`,
		},
		{
			name: "unknown key",
			stem: "x",
			file: "-- name: x\n-- min-version: 9\n-- engines: postgres\n-- description: d\nSELECT 1;\n",
			want: `line 2: unknown key "min-version" (want one of cost, description, engines, ` +
				`min_version, name, requires, source, tags)`,
		},
		{
			name: "duplicate key",
			stem: "x",
			file: "-- name: x\n-- engines: postgres\n-- description: one\n-- cost: light\n" +
				"-- description: two\nSELECT 1;\n",
			want: `line 5: duplicate key "description"`,
		},
		{
			name: "name differs from stem",
			stem: "pg_sequential",
			file: "-- engines: postgres\n-- name: pg_seq\n-- description: d\nSELECT 1;\n",
			want: `line 2: name "pg_seq" does not match file name "pg_sequential"`,
		},
		{
			name: "min_version without postgres",
			stem: "x",
			file: "-- name: x\n-- engines: sqlite\n-- description: d\n-- min_version: 120000\nSELECT 1;\n",
			want: `line 4: min_version needs engines: postgres`,
		},
		{
			name: "requires without postgres",
			stem: "x",
			file: "-- name: x\n-- engines: sqlite\n-- description: d\n-- requires: pgstattuple\nSELECT 1;\n",
			want: `line 4: requires needs engines: postgres`,
		},
		{
			name: "bad cost",
			stem: "x",
			file: "-- name: x\n-- engines: postgres\n-- cost: fast\n-- description: d\nSELECT 1;\n",
			want: `line 3: cost "fast" is not one of light, medium, heavy`,
		},
		{
			name: "min_version is not a number",
			stem: "x",
			file: "-- name: x\n-- engines: postgres\n-- description: d\n-- min_version: old\nSELECT 1;\n",
			want: `line 4: min_version "old" is not a number`,
		},
		{
			name: "header line without a colon",
			stem: "x",
			file: "-- name x\n-- engines: postgres\n-- description: d\nSELECT 1;\n",
			want: `line 1: want "-- key: value"`,
		},
		{
			name: "header fault wins over a body fault",
			stem: "x",
			file: "-- name: x\n-- engines: postgres\nSELECT 1;\nDELETE FROM t;\n",
			want: `missing required key "description"`,
		},
		{
			name: "body fault after a healthy header",
			stem: "x",
			file: okHead + "SELECT 1;\nDELETE FROM t;\n",
			want: "more than one statement",
		},
		{
			name: "write keyword in a healthy header",
			stem: "x",
			file: okHead + "SELECT * INTO copy_of_t FROM t;\n",
			want: `write keyword "into"`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			r, err := parseRecipe(test.stem, []byte(test.file))
			if err == nil {
				t.Fatalf("parseRecipe = %+v, want a refusal", r)
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("parseRecipe = %q, want it to contain %q", err, test.want)
			}
		})
	}
}

// TestParseRecipe pins the fields a healthy file yields: defaults, trimming and CRLF.
func TestParseRecipe(t *testing.T) {
	t.Run("minimal header", func(t *testing.T) {
		r, err := parseRecipe("tenant_check", recipeText(
			"-- name: tenant_check\n-- engines: postgres\n-- description: tenant tables without an index\n",
			"\n\nSELECT c.relname AS relation\nFROM pg_catalog.pg_class c;\n"))
		if err != nil {
			t.Fatalf("parseRecipe: %v", err)
		}
		want := recipe{
			Name:        "tenant_check",
			Engines:     []string{"postgres"},
			Description: "tenant tables without an index",
			Cost:        "light",
			SQL:         "SELECT c.relname AS relation\nFROM pg_catalog.pg_class c;",
		}
		if r.Name != want.Name || r.Description != want.Description || r.Cost != want.Cost {
			t.Errorf("recipe = %+v, want %+v", r, want)
		}
		if !slices.Equal(r.Engines, want.Engines) {
			t.Errorf("engines = %q, want %q", r.Engines, want.Engines)
		}
		if r.SQL != want.SQL {
			t.Errorf("sql = %q, want %q", r.SQL, want.SQL)
		}
		if r.MinVersion != 0 || r.Requires != nil {
			t.Errorf("min_version = %d, requires = %q, want both empty", r.MinVersion, r.Requires)
		}
	})

	t.Run("full header, tabs and crlf", func(t *testing.T) {
		file := strings.Join([]string{
			"-- name:\tx",
			"-- engines:\tpostgres ,",
			"-- description: a check",
			"-- min_version: 120000 ",
			"-- requires: pgstattuple, pg_stat_statements",
			"-- cost: heavy",
			"-- source: dataegret/pg-utils sql/x.sql @dc2abfe, MIT",
			"-- tags: bloat, size",
			"",
			"SELECT 1;",
			"",
		}, "\r\n")
		r, err := parseRecipe("x", []byte(file))
		if err != nil {
			t.Fatalf("parseRecipe: %v", err)
		}
		if r.MinVersion != 120000 {
			t.Errorf("min_version = %d, want 120000", r.MinVersion)
		}
		if r.Cost != "heavy" {
			t.Errorf("cost = %q, want heavy", r.Cost)
		}
		if want := []string{"pgstattuple", "pg_stat_statements"}; !slices.Equal(r.Requires, want) {
			t.Errorf("requires = %q, want %q", r.Requires, want)
		}
		if want := []string{"bloat", "size"}; !slices.Equal(r.Tags, want) {
			t.Errorf("tags = %q, want %q", r.Tags, want)
		}
		if r.Source == "" {
			t.Error("source is empty, want the provenance line")
		}
		if r.SQL != "SELECT 1;" {
			t.Errorf("sql = %q, want the body without CRLF", r.SQL)
		}
	})
}

// TestLoadFSSkips pins the directory rules: only *.sql files directly in the directory,
// so a NOTICE and a subdirectory stay invisible.
func TestLoadFSSkips(t *testing.T) {
	fsys := fstest.MapFS{
		"recipes/NOTICE":       {Data: []byte("license")},
		"recipes/x.sql":        {Data: recipeText("-- name: x\n-- engines: postgres\n-- description: d\n", "SELECT 1;")},
		"recipes/notes.txt":    {Data: []byte("ignore me")},
		"recipes/sub/y.sql":    {Data: recipeText("-- name: y\n-- engines: postgres\n-- description: d\n", "SELECT 1;")},
		"recipes/broken/z.sql": {Data: []byte("SELECT 1;")},
	}
	recipes, problems := loadFS(fsys, "recipes", "", originShipped)
	if len(problems) != 0 {
		t.Fatalf("problems = %v, want none", problems)
	}
	if len(recipes) != 1 || recipes["x"].Origin != originShipped {
		t.Fatalf("recipes = %v, want only x from the shipped origin", recipes)
	}
	if recipes["x"].Path != "" {
		t.Errorf("path = %q, want empty for a shipped recipe", recipes["x"].Path)
	}
	if recipes["x"].SQL != "SELECT 1;" {
		t.Errorf("sql = %q, want the body", recipes["x"].SQL)
	}
}

// TestLoadFSNoDuplicateNames pins that the "name equals stem" rule already makes a name
// claimed twice in one directory impossible: the second file is a name mismatch, and the
// duplicate branch in loadFS stays a safety net for a looser name rule.
func TestLoadFSNoDuplicateNames(t *testing.T) {
	body := recipeText("-- name: team_check\n-- engines: postgres\n-- description: d\n", "SELECT 1;")
	fsys := fstest.MapFS{
		"d/a.sql":    {Data: body},
		"d/b.sql":    {Data: body},
		"d/keep.sql": {Data: recipeText("-- name: keep\n-- engines: postgres\n-- description: d\n", "SELECT 1;")},
	}
	recipes, problems := loadFS(fsys, "d", "cfg/recipes", originUser)
	if _, ok := recipes["team_check"]; ok {
		t.Fatalf("recipes = %v, want the colliding name kept out", recipes)
	}
	if _, ok := recipes["keep"]; !ok {
		t.Fatalf("recipes = %v, want the healthy recipe kept", recipes)
	}
	if len(problems) != 2 || problems[0].Path != "cfg/recipes/a.sql" {
		t.Fatalf("problems = %v, want two naming both files", problems)
	}
	want := `recipe cfg/recipes/a.sql: line 1: name "team_check" does not match file name "a"`
	if got := problems[0].String(); got != want {
		t.Errorf("problem = %q, want %q", got, want)
	}
}

// TestLoadFSKeepsHealthyFiles pins that one bad file costs only itself.
func TestLoadFSKeepsHealthyFiles(t *testing.T) {
	fsys := fstest.MapFS{
		"d/broken.sql": {Data: []byte("-- name: broken\n-- description: no engines\nSELECT 1;")},
		"d/healthy.sql": {
			Data: recipeText("-- name: healthy\n-- engines: postgres\n-- description: d\n", "SELECT 1;"),
		},
	}
	recipes, problems := loadFS(fsys, "d", "", originProject)
	if len(recipes) != 1 || recipes["healthy"].Path != "healthy.sql" {
		t.Fatalf("recipes = %v, want the healthy file with its path", recipes)
	}
	if len(problems) != 1 || problems[0].Path != "broken.sql" {
		t.Fatalf("problems = %v, want one naming broken.sql", problems)
	}
	if !strings.Contains(problems[0].Detail, `missing required key "engines"`) {
		t.Errorf("detail = %q, want the missing key", problems[0].Detail)
	}
}

// TestLoadDir pins the directory-level rules: a missing directory is no problem, an
// unreadable one is one problem naming the path, and both drop no catalog.
func TestLoadDir(t *testing.T) {
	t.Run("missing directory", func(t *testing.T) {
		recipes, problems := loadDir(filepath.Join(t.TempDir(), "absent"), originUser)
		if len(recipes) != 0 || len(problems) != 0 {
			t.Fatalf("recipes = %v, problems = %v, want both empty", recipes, problems)
		}
	})

	t.Run("unreadable directory", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "recipes")
		if err := os.WriteFile(path, []byte("not a directory"), 0o600); err != nil {
			t.Fatal(err)
		}
		recipes, problems := loadDir(path, originUser)
		if len(recipes) != 0 {
			t.Fatalf("recipes = %v, want none", recipes)
		}
		if len(problems) != 1 || problems[0].Path != path {
			t.Fatalf("problems = %v, want one naming %s", problems, path)
		}
	})

	t.Run("an empty directory", func(t *testing.T) {
		recipes, problems := loadDir(t.TempDir(), originProject)
		if len(recipes) != 0 || len(problems) != 0 {
			t.Fatalf("recipes = %v, problems = %v, want both empty", recipes, problems)
		}
	})
}

// TestRecipeDirs pins the two on-disk sources in ascending precedence.
func TestRecipeDirs(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	want := []recipeDir{
		{Path: filepath.Join(xdg, "jmdb", "recipes"), Origin: originUser},
		{Path: filepath.Join(".jmdb", "recipes"), Origin: originProject},
	}
	if got := recipeDirs(); !slices.Equal(got, want) {
		t.Fatalf("recipeDirs = %v, want %v", got, want)
	}
}

// TestRecipeDirsWithoutHome pins that an unresolvable user directory is skipped, not
// reported: a directory that is not there is never a problem.
func TestRecipeDirsWithoutHome(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	got := recipeDirs()
	if len(got) != 1 || got[0].Origin != originProject {
		t.Fatalf("recipeDirs = %v, want only the project directory", got)
	}
}

// TestCatalogAddPrecedence pins the merge order and the shadow list it records.
func TestCatalogAddPrecedence(t *testing.T) {
	cat := catalog{Recipes: map[string]recipe{}}
	cat.add(map[string]recipe{"x": {Name: "x", Origin: originShipped}}, nil)
	cat.add(map[string]recipe{"x": {Name: "x", Origin: originUser, Path: "u/x.sql"}}, nil)
	cat.add(map[string]recipe{"x": {Name: "x", Origin: originProject, Path: "p/x.sql"}}, nil)

	got := cat.Recipes["x"]
	if got.Origin != originProject || got.Path != "p/x.sql" {
		t.Fatalf("winner = %+v, want the project file", got)
	}
	if want := []origin{originShipped, originUser}; !slices.Equal(got.Overrides, want) {
		t.Fatalf("overrides = %v, want %v", got.Overrides, want)
	}

	other := catalog{Recipes: map[string]recipe{}}
	other.add(map[string]recipe{"y": {Name: "y", Origin: originUser}}, nil)
	if got := other.Recipes["y"].Overrides; len(got) != 0 {
		t.Fatalf("overrides = %v, want none for a name nobody shadowed", got)
	}
}

// TestLoadCatalog pins the resolved catalog: project over user, problems sorted by path.
func TestLoadCatalog(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	xdg := filepath.Join(root, "xdg")
	t.Setenv("XDG_CONFIG_HOME", xdg)

	user := filepath.Join(xdg, "jmdb", "recipes")
	project := filepath.Join(root, ".jmdb", "recipes")
	for _, dir := range []string{user, project} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	team := recipeText("-- name: team_check\n-- engines: postgres\n-- description: team rule\n", "SELECT 1;")
	if err := os.WriteFile(filepath.Join(user, "team_check.sql"), team, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "team_check.sql"), team, 0o600); err != nil {
		t.Fatal(err)
	}
	userOnly := recipeText("-- name: user_only\n-- engines: postgres\n-- description: user rule\n", "SELECT 1;")
	if err := os.WriteFile(filepath.Join(user, "user_only.sql"), userOnly, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "aaa_broken.sql"), []byte("SELECT 1;"), 0o600); err != nil {
		t.Fatal(err)
	}

	cat := loadCatalog()
	winner, ok := cat.Recipes["team_check"]
	if !ok {
		t.Fatalf("recipes = %v, want team_check", cat.Recipes)
	}
	if winner.Origin != originProject || winner.Path != filepath.Join(".jmdb", "recipes", "team_check.sql") {
		t.Fatalf("winner = %+v, want the project file", winner)
	}
	if want := []origin{originUser}; !slices.Equal(winner.Overrides, want) {
		t.Fatalf("overrides = %v, want %v", winner.Overrides, want)
	}
	if got := cat.Recipes["user_only"].Origin; got != originUser {
		t.Fatalf("user_only origin = %v, want user", got)
	}
	if len(cat.Problems) != 1 || cat.Problems[0].Path != filepath.Join(".jmdb", "recipes", "aaa_broken.sql") {
		t.Fatalf("problems = %v, want one naming the broken project file", cat.Problems)
	}
}

// TestLoadCatalogSortsProblems keeps stderr deterministic whatever the directory holds.
func TestLoadCatalogSortsProblems(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "xdg"))
	project := filepath.Join(root, ".jmdb", "recipes")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"b.sql", "a.sql"} {
		if err := os.WriteFile(filepath.Join(project, name), []byte("SELECT 1;"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	cat := loadCatalog()
	if len(cat.Problems) != 2 {
		t.Fatalf("problems = %v, want two", cat.Problems)
	}
	if !slices.IsSortedFunc(cat.Problems, func(a, b problem) int { return strings.Compare(a.Path, b.Path) }) {
		t.Fatalf("problems = %v, want them sorted by path", cat.Problems)
	}
}

// shippedRecipeNames is the curated catalog of research.md R8, sorted.
var shippedRecipeNames = []string{
	"pg_blocking",
	"pg_config_drift",
	"pg_index_bloat",
	"pg_index_progress",
	"pg_indexes_with_nulls",
	"pg_long_activity",
	"pg_low_used_indexes",
	"pg_partial_index_candidates",
	"pg_redundant_indexes",
	"pg_replication",
	"pg_seq_scans",
	"pg_statements",
	"pg_strange_fk",
	"pg_table_bloat",
	"pg_top_tables",
	"pg_vacuum_progress",
	"pg_write_activity",
}

// aliasPattern finds one output column alias. No recipe puts AS anywhere but on an output
// column, so the match count is the column count the listing and an agent will see.
var aliasPattern = regexp.MustCompile(`(?i)\bAS\s+([A-Za-z_][A-Za-z0-9_]*)`)

// snakeCase is the shape FR-005 requires of a name and FR-015 of a column alias.
var snakeCase = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// TestShippedCatalog pins the shipped catalog against research.md R8. Every entry must
// parse on its own name, and its body must stay one read-only statement with at most four
// named output columns, so no recipe can reach a server as a broken or noisy query.
func TestShippedCatalog(t *testing.T) {
	recipes, problems := loadFS(recipesFS, embeddedDir, "", originShipped)
	if len(problems) != 0 {
		t.Fatalf("problems = %v, want a healthy shipped catalog", problems)
	}
	names := make([]string, 0, len(recipes))
	for name := range recipes {
		names = append(names, name)
	}
	slices.Sort(names)
	if !slices.Equal(names, shippedRecipeNames) {
		t.Fatalf("catalog = %v, want %v", names, shippedRecipeNames)
	}

	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			data, err := fs.ReadFile(recipesFS, embeddedDir+"/"+name+".sql")
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			r, err := parseRecipe(name, data)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			checkShippedRecipe(t, r)
		})
	}
}

// checkShippedRecipe pins one recipe: the header fields the listing prints and the body
// rules a recipe may never break.
func checkShippedRecipe(t *testing.T, r recipe) {
	t.Helper()
	if !snakeCase.MatchString(r.Name) {
		t.Fatalf("name = %q, want lowercase snake_case", r.Name)
	}
	if r.Origin != originShipped {
		t.Errorf("origin = %v, want shipped", r.Origin)
	}
	if len(r.Engines) == 0 || r.Engines[0] != "postgres" {
		t.Errorf("engines = %q, want postgres declared", r.Engines)
	}
	if r.Description == "" || len(r.Description) > 100 || strings.HasSuffix(r.Description, ".") {
		t.Errorf("description = %q, want one line under 100 chars without a trailing period", r.Description)
	}
	if r.Source == "" {
		t.Error("source is empty, want the upstream provenance")
	}
	if err := checkBody(r.SQL); err != nil {
		t.Errorf("checkBody: %v", err)
	}
	code, err := codeOnly(r.SQL)
	if err != nil {
		t.Fatalf("codeOnly: %v", err)
	}
	aliases := aliasPattern.FindAllStringSubmatch(code, -1)
	if len(aliases) == 0 || len(aliases) > 4 {
		t.Fatalf("aliases = %d, want 1 to 4 columns", len(aliases))
	}
	for _, match := range aliases {
		if !snakeCase.MatchString(match[1]) {
			t.Errorf("alias %q is not lowercase snake_case", match[1])
		}
	}
	if !strings.Contains(strings.ToUpper(code), "ORDER BY") {
		t.Error("body has no ORDER BY, want a deterministic row order")
	}
}

// TestOriginString pins the three names the listing prints.
func TestOriginString(t *testing.T) {
	for _, test := range []struct {
		o    origin
		want string
	}{
		{originShipped, "shipped"},
		{originUser, "user"},
		{originProject, "project"},
	} {
		if got := test.o.String(); got != test.want {
			t.Errorf("origin(%d).String() = %q, want %q", test.o, got, test.want)
		}
	}
}

// TestParseRecipeNameRule pins FR-005: a name that could be read as a flag or a path never
// becomes a recipe, and the refusal names the offending name.
func TestParseRecipeNameRule(t *testing.T) {
	for _, test := range []struct{ name, stem string }{
		{name: "uppercase", stem: "Team_Check"},
		{name: "dash", stem: "team-check"},
		{name: "leading digit", stem: "1team"},
	} {
		t.Run(test.name, func(t *testing.T) {
			file := "-- name: " + test.stem + "\n-- engines: postgres\n-- description: d\nSELECT 1;\n"
			r, err := parseRecipe(test.stem, []byte(file))
			if err == nil {
				t.Fatalf("parseRecipe = %+v, want a refusal", r)
			}
			want := `name "` + test.stem + `" must match ^[a-z][a-z0-9_]*$`
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("parseRecipe = %q, want it to contain %q", err, want)
			}
		})
	}
}

// TestLoadFSRejectsAnUnsafeName pins that the name problem names the file, so the caller can
// find and rename it.
func TestLoadFSRejectsAnUnsafeName(t *testing.T) {
	fsys := fstest.MapFS{
		"d/Team.sql": {Data: recipeText("-- name: Team\n-- engines: postgres\n-- description: d\n", "SELECT 1;")},
	}
	recipes, problems := loadFS(fsys, "d", "cfg/recipes", originUser)
	if len(recipes) != 0 {
		t.Fatalf("recipes = %v, want none", recipes)
	}
	if len(problems) != 1 {
		t.Fatalf("problems = %v, want one", problems)
	}
	want := `recipe cfg/recipes/Team.sql: name "Team" must match ^[a-z][a-z0-9_]*$`
	if got := problems[0].String(); got != want {
		t.Errorf("problem = %q, want %q", got, want)
	}
}
