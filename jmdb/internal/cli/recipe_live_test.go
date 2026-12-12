package cli_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// recipeNames lists the shipped catalog from the embedded directory, so a new recipe
// is covered by this test without editing it.
func recipeNames(t *testing.T) []string {
	t.Helper()
	// The harness chdirs into a temp dir, so the catalog is resolved from this file.
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate test file")
	}
	entries, err := os.ReadDir(filepath.Join(filepath.Dir(file), "recipes"))
	if err != nil {
		t.Fatalf("read recipes dir: %v", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		names = append(names, strings.TrimSuffix(entry.Name(), ".sql"))
	}
	return names
}

// TestRecipeLive runs every shipped recipe against a real PostgreSQL and expects either
// rows or a clean empty result; refusals for an unmet requirement are reported, not failed.
func TestRecipeLive(t *testing.T) {
	url := engineURL(t, "JMDB_TEST_PG_URL")
	setup(t)
	t.Setenv("JMDB_URL", url)

	for _, name := range recipeNames(t) {
		t.Run(name, func(t *testing.T) {
			stdout, stderr, code := run(t, "recipe", "run", name, "--limit", "5")
			if code == 2 && (strings.Contains(stderr, "requires extension") || strings.Contains(stderr, "needs PostgreSQL")) {
				t.Skipf("requirement unmet on this server: %s", strings.TrimSpace(stderr))
			}
			if code != 0 {
				t.Fatalf("exit code = %d, want 0 (stdout %q, stderr %q)", code, stdout, stderr)
			}
			if strings.TrimSpace(stdout) == "" {
				t.Fatalf("no header row for %s", name)
			}
			if strings.Contains(stdout, "error:") {
				t.Fatalf("error line on stdout for %s: %q", name, stdout)
			}
		})
	}
}

// TestRecipeLiveStrangeFK proves a shipped check reports the seeded mismatch, which is
// the one thing a catalog run cannot fake: the SQL has to be right about pg_catalog.
func TestRecipeLiveStrangeFK(t *testing.T) {
	url := engineURL(t, "JMDB_TEST_PG_URL")
	setup(t)
	t.Setenv("JMDB_URL", url)

	parent, child := uniqueTable("jmdb_recipe_parent_"), uniqueTable("jmdb_recipe_child_")
	t.Cleanup(func() {
		run(t, "exec", "DROP TABLE IF EXISTS \""+child+"\" CASCADE")
		run(t, "exec", "DROP TABLE IF EXISTS \""+parent+"\" CASCADE")
	})
	if _, stderr, code := run(t, "exec", "CREATE TABLE "+parent+" (id integer PRIMARY KEY)"); code != 0 {
		t.Fatalf("create parent: %s", stderr)
	}
	if _, stderr, code := run(t, "exec",
		"CREATE TABLE "+child+" (id bigint PRIMARY KEY, parent_id bigint REFERENCES "+parent+"(id))"); code != 0 {
		t.Fatalf("create child: %s", stderr)
	}

	stdout, stderr, code := run(t, "recipe", "run", "pg_strange_fk")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, child+"_id") && !strings.Contains(stdout, child+".parent_id") &&
		!strings.Contains(stdout, "parent_id") {
		t.Fatalf("pg_strange_fk missed the seeded mismatch: %q", stdout)
	}
	if !strings.Contains(stdout, parent) {
		t.Fatalf("pg_strange_fk did not name the parent table %s: %q", parent, stdout)
	}
}
