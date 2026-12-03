package cli_test

import "testing"

// TestCountQuotesTheTableName covers the second caller of the same defect: count
// built its statement with literal quotes, so a quoted name broke there too.
func TestCountQuotesTheTableName(t *testing.T) {
	setup(t)
	t.Setenv("JMDB_URL", seedDB(t, "quoted.db", []string{
		`CREATE TABLE "has""quote"(x INTEGER)`,
		`INSERT INTO "has""quote" VALUES (1),(2),(3)`,
	}))
	stdout, stderr, code := run(t, "count", `has"quote`, "x > 1")
	if code != 0 {
		t.Fatalf("code = %d, want 0 (stderr %q)", code, stderr)
	}
	if stdout != "2\n" {
		t.Fatalf("stdout = %q, want %q", stdout, "2\n")
	}
}
