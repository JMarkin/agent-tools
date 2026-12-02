package cli_test

import (
	"os"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/cli"
)

// TestVersionReportsBuildVersion covers the release contract: the stamped
// version is the whole stdout line, and --version touches no state.
func TestVersionReportsBuildVersion(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("JMDB_URL", "")

	stdout, stderr, code := run(t, "--version")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if want := "jmdb version " + cli.Version + "\n"; stdout != want {
		t.Fatalf("stdout = %q, want %q", stdout, want)
	}
	if _, err := os.Stat(".jmdb"); !os.IsNotExist(err) {
		t.Fatalf("--version created .jmdb: %v", err)
	}
}
