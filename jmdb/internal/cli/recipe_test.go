package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// recipeProject writes one recipe file into the project recipe directory, so a case never
// depends on the shipped catalog.
func recipeProject(t *testing.T, name, text string) {
	t.Helper()
	dir := filepath.Join(".jmdb", "recipes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	path := filepath.Join(dir, name+".sql")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// recipeSetup isolates a run from the shipped catalog's user level, so a recipe on the
// developer's machine cannot reach a case.
func recipeSetup(t *testing.T) {
	t.Helper()
	setup(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
}

// recipeHeader builds the minimum valid header for engine.
func recipeHeader(name, engine string) string {
	return "-- name: " + name + "\n-- engines: " + engine + "\n-- description: Test recipe\n\n"
}

// TestRecipeRunNeedsConnection pins the existing no_conn contract: a named recipe with no
// active connection fails exactly like every other query command.
func TestRecipeRunNeedsConnection(t *testing.T) {
	recipeSetup(t)
	recipeProject(t, "team_ping", recipeHeader("team_ping", "postgres")+"SELECT 1 AS one;\n")

	stdout, stderr, code := run(t, "recipe", "run", "team_ping")
	if code != 3 {
		t.Errorf("exit code = %d, want 3 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	if !strings.Contains(stderr, "error:no_conn|") {
		t.Errorf("stderr = %q, want a no_conn error", stderr)
	}
}

// TestRecipeRunUnknownName pins the not-found code and the hint that leads to the listing.
func TestRecipeRunUnknownName(t *testing.T) {
	recipeSetup(t)

	stdout, stderr, code := run(t, "recipe", "run", "no_such_recipe")
	if code != 4 {
		t.Errorf("exit code = %d, want 4 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	for _, want := range []string{"error:not_found|unknown recipe no_such_recipe", "hint: jmdb recipe list"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want it to contain %q", stderr, want)
		}
	}
}

// TestRecipeRunRefusesWrongEngine pins that the engine gate runs before any connection:
// the sqlite URL points into a directory that does not exist, so an attempted connect would
// fail with conn_error instead of the usage refusal.
func TestRecipeRunRefusesWrongEngine(t *testing.T) {
	recipeSetup(t)
	recipeProject(t, "pg_only", recipeHeader("pg_only", "postgres")+"SELECT 1 AS one;\n")
	missing := filepath.Join(t.TempDir(), "missing")
	t.Setenv("JMDB_URL", "sqlite://"+filepath.ToSlash(filepath.Join(missing, "db.sqlite")))

	stdout, stderr, code := run(t, "recipe", "run", "pg_only")
	if code != 2 {
		t.Errorf("exit code = %d, want 2 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	if want := "error:usage|recipe pg_only needs engines postgres, active connection is sqlite"; !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, want)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("stat %s = %v, want it to stay absent: a connection was attempted", missing, err)
	}
}

// TestRecipeRunBrokenRequestedFile pins the config outcome: the requested name is the
// broken one, so its detail and the listing hint both reach stderr.
func TestRecipeRunBrokenRequestedFile(t *testing.T) {
	recipeSetup(t)
	recipeProject(t, "broken_check", "SELECT 1 AS one;\n")

	stdout, stderr, code := run(t, "recipe", "run", "broken_check")
	if code != 3 {
		t.Errorf("exit code = %d, want 3, the config code (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	for _, want := range []string{
		"recipe .jmdb/recipes/broken_check.sql:",
		"recipe broken_check failed to load",
		"hint: jmdb recipe list",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want it to contain %q", stderr, want)
		}
	}
}

// TestRecipeRunPrintsRowsAndOrigin pins a healthy run: rows on stdout in the query format,
// the origin note and an unrelated broken file on stderr only, exit 0.
func TestRecipeRunPrintsRowsAndOrigin(t *testing.T) {
	recipeSetup(t)
	recipeProject(t, "team_ping", recipeHeader("team_ping", "sqlite")+"SELECT 1 AS one;\n")
	recipeProject(t, "broken_check", "SELECT 1 AS one;\n")
	t.Setenv("JMDB_URL", sqliteURL(t, "recipe.db"))

	stdout, stderr, code := run(t, "recipe", "run", "team_ping")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if want := "one\n1\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	for _, want := range []string{
		"note:recipe team_ping from .jmdb/recipes/team_ping.sql",
		"recipe .jmdb/recipes/broken_check.sql:",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want it to contain %q", stderr, want)
		}
	}
}

// TestRecipeRunOriginNoteNamesOverriddenSources pins the shadow mark on the note, so a
// replaced definition is never silent.
func TestRecipeRunOriginNoteNamesOverriddenSources(t *testing.T) {
	recipeSetup(t)
	// A user-level file with a name no shipped recipe carries still lists what it shadowed.
	user := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "jmdb", "recipes")
	if err := os.MkdirAll(user, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", user, err)
	}
	text := recipeHeader("team_ping", "sqlite") + "SELECT 1 AS one;\n"
	if err := os.WriteFile(filepath.Join(user, "team_ping.sql"), []byte(text), 0o644); err != nil {
		t.Fatalf("write user recipe: %v", err)
	}
	recipeProject(t, "team_ping", recipeHeader("team_ping", "sqlite")+"SELECT 2 AS two;\n")
	t.Setenv("JMDB_URL", sqliteURL(t, "recipe.db"))

	stdout, stderr, code := run(t, "recipe", "run", "team_ping")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if want := "two\n2\n"; stdout != want {
		t.Errorf("stdout = %q, want %q, the project file's rows", stdout, want)
	}
	if want := "note:recipe team_ping from .jmdb/recipes/team_ping.sql (overrides user)"; !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, want)
	}
}

// TestRecipeRunServerError pins FR-012: the server's rejection is a sql_error carrying the
// recipe name, with no rows and no partial output.
func TestRecipeRunServerError(t *testing.T) {
	recipeSetup(t)
	recipeProject(t, "team_bad_column",
		recipeHeader("team_bad_column", "sqlite")+"SELECT nosuchcolumn FROM sqlite_master;\n")
	t.Setenv("JMDB_URL", sqliteURL(t, "recipe.db"))

	stdout, stderr, code := run(t, "recipe", "run", "team_bad_column")
	if code != 12 {
		t.Errorf("exit code = %d, want 12 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want no rows", stdout)
	}
	if want := "error:sql_error|recipe team_bad_column: "; !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, want)
	}
}

// recipeLines splits a listing into its lines, dropping the trailing newline.
func recipeLines(stdout string) []string {
	if strings.TrimSpace(stdout) == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
}

// recipeFields splits one text listing line into its TAB-separated fields.
func recipeFields(t *testing.T, line string) []string {
	t.Helper()
	fields := strings.Split(line, "\t")
	if len(fields) < 5 {
		t.Fatalf("line %q = %q, want at least five TAB-separated fields", line, fields)
	}
	return fields
}

// TestRecipeListTextShape pins the text listing of contracts/recipe-cli.md: one line per
// recipe, five TAB-separated fields, sorted by name.
func TestRecipeListTextShape(t *testing.T) {
	recipeSetup(t)
	recipeProject(t, "team_zeta", recipeHeader("team_zeta", "sqlite")+"SELECT 1 AS one;\n")
	recipeProject(t, "team_alpha", recipeHeader("team_alpha", "sqlite")+"SELECT 1 AS one;\n")

	stdout, stderr, code := run(t, "recipe", "list")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	lines := recipeLines(stdout)
	names := make([]string, len(lines))
	for i, line := range lines {
		names[i] = recipeFields(t, line)[0]
	}
	if !slices.IsSorted(names) {
		t.Errorf("names = %q, want them sorted", names)
	}
	if want := "pg_seq_scans\tpostgres\tshipped\tlight\t" +
		"Tables read by sequential scans that walked over many rows"; !slices.Contains(lines, want) {
		t.Errorf("lines = %q, want the shipped line %q", lines, want)
	}
	if want := "team_alpha\tsqlite\tproject\tlight\tTest recipe"; !slices.Contains(lines, want) {
		t.Errorf("lines = %q, want the project line %q", lines, want)
	}
}

// TestRecipeListJSON pins the machine-readable listing: one array, every contract field on
// every object, and the SQL present so an agent can read a recipe from `list` alone.
func TestRecipeListJSON(t *testing.T) {
	recipeSetup(t)
	recipeProject(t, "team_json", recipeHeader("team_json", "sqlite")+"SELECT 1 AS one;\n")

	stdout, stderr, code := run(t, "recipe", "list", "--json")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	var docs []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(stdout), &docs); err != nil {
		t.Fatalf("stdout is not one JSON array: %v (stdout %q)", err, stdout)
	}
	wantKeys := []string{
		"name", "engines", "origin", "path", "overrides", "description",
		"cost", "min_version", "requires", "source", "sql",
	}
	byName := make(map[string]map[string]json.RawMessage, len(docs))
	names := make([]string, len(docs))
	for i, doc := range docs {
		if len(doc) != len(wantKeys) {
			t.Errorf("object %d has %d fields, want exactly %d: %v", i, len(doc), len(wantKeys), doc)
		}
		for _, key := range wantKeys {
			if _, ok := doc[key]; !ok {
				t.Errorf("object %d misses %q", i, key)
			}
		}
		var name string
		if err := json.Unmarshal(doc["name"], &name); err != nil {
			t.Fatalf("name is not a string: %v", err)
		}
		names[i] = name
		byName[name] = doc
	}
	if !slices.IsSorted(names) {
		t.Errorf("names = %q, want the array sorted by name", names)
	}

	shipped, ok := byName["pg_strange_fk"]
	if !ok {
		t.Fatalf("names = %q, want the shipped catalog in the array", names)
	}
	for key, want := range map[string]string{
		"engines":     `["postgres"]`,
		"origin":      `"shipped"`,
		"path":        `""`,
		"overrides":   `[]`,
		"cost":        `"light"`,
		"min_version": `0`,
		"requires":    `[]`,
	} {
		if got := string(shipped[key]); got != want {
			t.Errorf("pg_strange_fk %s = %s, want %s", key, got, want)
		}
	}
	var sql string
	if err := json.Unmarshal(shipped["sql"], &sql); err != nil || !strings.HasPrefix(sql, "SELECT") {
		t.Errorf("sql = %q (err %v), want the recipe body", sql, err)
	}
	if got := string(shipped["source"]); !strings.Contains(got, "dataegret/pg-utils") {
		t.Errorf("source = %s, want the provenance line", got)
	}

	project, ok := byName["team_json"]
	if !ok {
		t.Fatalf("names = %q, want the project recipe", names)
	}
	for key, want := range map[string]string{
		"engines": `["sqlite"]`,
		"origin":  `"project"`,
		"path":    `".jmdb/recipes/team_json.sql"`,
	} {
		if got := string(project[key]); got != want {
			t.Errorf("team_json %s = %s, want %s", key, got, want)
		}
	}
}

// TestRecipeListPrettyIndentsJSON pins that --pretty goes through JSON only.
func TestRecipeListPrettyIndentsJSON(t *testing.T) {
	recipeSetup(t)

	stdout, stderr, code := run(t, "recipe", "list", "--json", "--pretty")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.HasPrefix(stdout, "[\n  {") {
		t.Errorf("stdout = %q, want it indented", stdout)
	}
	var docs []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(stdout), &docs); err != nil {
		t.Fatalf("pretty stdout is not one JSON array: %v", err)
	}

	stdout, stderr, code = run(t, "recipe", "list", "--pretty")
	if code != 2 || stdout != "" {
		t.Errorf("exit code = %d, stdout = %q, want a usage refusal with no output (stderr %q)", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "--pretty requires --json") {
		t.Errorf("stderr = %q, want the --pretty refusal", stderr)
	}
}

// TestRecipeListMarksOverrides pins that a name keeps one line and carries the source it
// shadowed, in text and in JSON.
func TestRecipeListMarksOverrides(t *testing.T) {
	recipeSetup(t)
	recipeProject(t, "pg_seq_scans",
		"-- name: pg_seq_scans\n-- engines: postgres\n-- description: Team override\n\nSELECT 1 AS one;\n")

	t.Run("text", func(t *testing.T) {
		stdout, _, code := run(t, "recipe", "list")
		if code != 0 {
			t.Fatalf("exit code = %d, want 0", code)
		}
		var found []string
		for _, line := range recipeLines(stdout) {
			if recipeFields(t, line)[0] == "pg_seq_scans" {
				found = append(found, line)
			}
		}
		want := "pg_seq_scans\tpostgres\tproject\tlight\tTeam override\toverrides=shipped"
		if !slices.Equal(found, []string{want}) {
			t.Fatalf("lines = %q, want exactly %q", found, want)
		}
	})

	t.Run("json", func(t *testing.T) {
		stdout, _, code := run(t, "recipe", "list", "--json")
		if code != 0 {
			t.Fatalf("exit code = %d, want 0", code)
		}
		var docs []struct {
			Name      string   `json:"name"`
			Origin    string   `json:"origin"`
			Overrides []string `json:"overrides"`
		}
		if err := json.Unmarshal([]byte(stdout), &docs); err != nil {
			t.Fatalf("stdout is not one JSON array: %v", err)
		}
		for _, doc := range docs {
			if doc.Name != "pg_seq_scans" {
				continue
			}
			if doc.Origin != "project" || !slices.Equal(doc.Overrides, []string{"shipped"}) {
				t.Fatalf("object = %+v, want the project file overriding shipped", doc)
			}
			return
		}
		t.Fatalf("stdout = %q, want a pg_seq_scans object", stdout)
	})
}

// TestRecipeListEngineFilter pins that --engine narrows the listing to the recipes that
// declare it.
func TestRecipeListEngineFilter(t *testing.T) {
	recipeSetup(t)
	recipeProject(t, "team_pg", recipeHeader("team_pg", "postgres")+"SELECT 1 AS one;\n")
	recipeProject(t, "team_lite", recipeHeader("team_lite", "sqlite")+"SELECT 1 AS one;\n")

	stdout, stderr, code := run(t, "recipe", "list", "--engine", "sqlite")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	names := make([]string, 0, len(stdout))
	for _, line := range recipeLines(stdout) {
		fields := recipeFields(t, line)
		if fields[1] != "sqlite" {
			t.Errorf("line = %q, want engines sqlite only", line)
		}
		names = append(names, fields[0])
	}
	if !slices.Equal(names, []string{"team_lite"}) {
		t.Errorf("names = %q, want only the sqlite recipe", names)
	}
}

// TestRecipeListKeepsHealthyRecipes pins that a broken file costs its own line on stderr
// and the exit code, never the healthy recipes on stdout.
func TestRecipeListKeepsHealthyRecipes(t *testing.T) {
	recipeSetup(t)
	recipeProject(t, "healthy_team", recipeHeader("healthy_team", "postgres")+"SELECT 1 AS one;\n")
	recipeProject(t, "broken_team", "SELECT 1 AS one;\n")

	stdout, stderr, code := run(t, "recipe", "list")
	if code != 3 {
		t.Errorf("exit code = %d, want 3, the config code (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, "healthy_team\tpostgres\tproject") {
		t.Errorf("stdout = %q, want the healthy recipe listed", stdout)
	}
	if !strings.Contains(stdout, "pg_seq_scans\t") {
		t.Errorf("stdout = %q, want the shipped catalog listed", stdout)
	}
	for _, want := range []string{"recipe .jmdb/recipes/broken_team.sql:", "error:no_conn|"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want it to contain %q", stderr, want)
		}
	}
}

// TestRecipeShow pins the detail view of a shipped recipe: header fields, a blank line, the
// body verbatim — with no config file and no connection.
func TestRecipeShow(t *testing.T) {
	recipeSetup(t)

	stdout, stderr, code := run(t, "recipe", "show", "pg_strange_fk")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	head, body, ok := strings.Cut(stdout, "\n\n")
	if !ok {
		t.Fatalf("stdout = %q, want a header, a blank line and the body", stdout)
	}
	wantLines := []string{
		"name: pg_strange_fk",
		"engines: postgres",
		"origin: shipped",
		"cost: light",
		"description: Foreign keys whose column types differ from their target column",
		"source: dataegret/pg-utils sql/check_strange_fk.sql @dc2abfeba584a294940875b0ec2d55e1567d629a, MIT",
	}
	if got := strings.Split(head, "\n"); !slices.Equal(got, wantLines) {
		t.Errorf("header = %q, want %q", got, wantLines)
	}
	if !strings.HasPrefix(body, "SELECT\n") {
		t.Errorf("body = %q, want the recipe SQL verbatim", body)
	}
}

// TestRecipeShowProjectRecipe pins the fields only a file recipe carries: the origin, the
// path, the version floor and the extension list.
func TestRecipeShowProjectRecipe(t *testing.T) {
	recipeSetup(t)
	recipeProject(t, "team_versioned", strings.Join([]string{
		"-- name: team_versioned",
		"-- engines: postgres",
		"-- description: versioned check",
		"-- min_version: 120000",
		"-- requires: pgstattuple",
		"",
		"SELECT 1 AS one;",
	}, "\n")+"\n")

	stdout, stderr, code := run(t, "recipe", "show", "team_versioned")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	head, body, ok := strings.Cut(stdout, "\n\n")
	if !ok {
		t.Fatalf("stdout = %q, want a header, a blank line and the body", stdout)
	}
	wantLines := []string{
		"name: team_versioned",
		"engines: postgres",
		"origin: project",
		"cost: light",
		"description: versioned check",
		"min_version: 120000",
		"requires: pgstattuple",
		"path: .jmdb/recipes/team_versioned.sql",
	}
	if got := strings.Split(head, "\n"); !slices.Equal(got, wantLines) {
		t.Errorf("header = %q, want %q", got, wantLines)
	}
	if want := "SELECT 1 AS one;\n"; body != want {
		t.Errorf("body = %q, want %q", body, want)
	}
}

// TestRecipeShowUnknownName pins the not-found code and the hint that leads to the listing.
func TestRecipeShowUnknownName(t *testing.T) {
	recipeSetup(t)

	stdout, stderr, code := run(t, "recipe", "show", "no_such_recipe")
	if code != 4 {
		t.Errorf("exit code = %d, want 4 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	for _, want := range []string{"error:not_found|unknown recipe no_such_recipe", "hint: jmdb recipe list"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want it to contain %q", stderr, want)
		}
	}
}

// TestRecipeDiscoverWithoutConfig pins the invariant that list and show read no config: a
// directory with no .jmdb and no store still lists and shows.
func TestRecipeDiscoverWithoutConfig(t *testing.T) {
	setup(t)
	if err := os.RemoveAll(".jmdb"); err != nil {
		t.Fatalf("remove .jmdb: %v", err)
	}

	stdout, stderr, code := run(t, "recipe", "list")
	if code != 0 {
		t.Fatalf("list exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, "pg_strange_fk\t") {
		t.Errorf("stdout = %q, want the shipped catalog without a config file", stdout)
	}

	stdout, stderr, code = run(t, "recipe", "show", "pg_strange_fk")
	if code != 0 {
		t.Fatalf("show exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.HasPrefix(stdout, "name: pg_strange_fk\n") {
		t.Errorf("stdout = %q, want the recipe details", stdout)
	}
}

// TestRecipeMissingName pins the usage code for a discovery command without its argument.
func TestRecipeMissingName(t *testing.T) {
	recipeSetup(t)
	for _, sub := range []string{"run", "show"} {
		t.Run(sub, func(t *testing.T) {
			stdout, stderr, code := run(t, "recipe", sub)
			if code != 2 {
				t.Errorf("exit code = %d, want 2 (stderr %q)", code, stderr)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			if !strings.Contains(stderr, "error:usage|") {
				t.Errorf("stderr = %q, want a usage error", stderr)
			}
		})
	}
}
