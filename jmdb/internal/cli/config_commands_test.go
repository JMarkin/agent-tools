package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/dberr"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

// storeFile points the run at a temporary XDG home and an empty project
// directory, then returns the user-level store the shared commands write.
func storeFile(t *testing.T) string {
	t.Helper()
	t.Chdir(t.TempDir())
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("JMDB_CONFIG", "")
	t.Setenv("JMDB_URL", "")
	return filepath.Join(home, "jmdb", "config.toml")
}

// writeStore stores body at path, creating the parent directory.
func writeStore(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// readStoreDoc reads the store as a document, so a test asserts what a write kept.
func readStoreDoc(t *testing.T, path string) map[string]any {
	t.Helper()
	doc, err := libconfig.ReadDocument(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return doc
}

// TestConfigShowReportsStoreAndReadonlyDefault covers US1: the payload names the
// path, every connection and the value readonly takes when the file is silent.
func TestConfigShowReportsStoreAndReadonlyDefault(t *testing.T) {
	path := storeFile(t)
	writeStore(t, path, `active = "prod"

[connections.prod]
url = "postgres://app:pw-shaped-1a2b@db.example.com:5432/app"
driver = "postgres"

[connections.local]
url = "sqlite:///tmp/local.db"
driver = "sqlite"
readonly = true
`)

	stdout, stderr, code := run(t, "config")
	if code != dberr.CodeOK {
		t.Fatalf("code = %d, want %d (%q)", code, dberr.CodeOK, stderr)
	}
	for _, want := range []string{
		"path = " + path + "\n",
		`active = "prod" # file`,
		`connections.local.driver = "sqlite" # file`,
		`connections.local.readonly = true # file`,
		`connections.local.url = "sqlite:///tmp/local.db" # file`,
		`connections.prod.readonly = false # default`,
		`connections.prod.url = <masked> # file`,
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout = %q, want it to contain %q", stdout, want)
		}
	}
	if strings.Contains(stdout+stderr, "pw-shaped-1a2b") {
		t.Errorf("password leaked into the output: %q", stdout+stderr)
	}
}

// TestConfigPathPrintsOnlyThePath covers the two scope destinations too.
func TestConfigPathPrintsOnlyThePath(t *testing.T) {
	user := storeFile(t)
	cases := map[string]struct {
		args []string
		want string
	}{
		"default": {args: []string{"config", "path"}, want: user},
		"global":  {args: []string{"config", "path", "--global"}, want: user},
		"local":   {args: []string{"config", "path", "--local"}, want: filepath.Join(".jmdb", "config.toml")},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			stdout, stderr, code := run(t, tc.args...)
			if code != dberr.CodeOK {
				t.Fatalf("code = %d (%q)", code, stderr)
			}
			if stdout != tc.want+"\n" {
				t.Errorf("stdout = %q, want %q", stdout, tc.want+"\n")
			}
			if stderr != "" {
				t.Errorf("stderr = %q, want empty", stderr)
			}
		})
	}
}

// TestConfigSetKeepsUnknownKeysAndUnsetRemovesOne covers the store keys and the
// unknown-key survival a write owes the user.
func TestConfigSetKeepsUnknownKeysAndUnsetRemovesOne(t *testing.T) {
	path := storeFile(t)
	writeStore(t, path, "handwritten = \"keep\"\n")

	stdout, stderr, code := run(t, "config", "set",
		"connections.dev.url=sqlite:///tmp/dev.db", "connections.dev.driver=sqlite", "active=dev")
	if code != dberr.CodeOK {
		t.Fatalf("set code = %d (%q)", code, stderr)
	}
	if stdout != "" || stderr != "" {
		t.Errorf("set printed stdout %q stderr %q, want nothing", stdout, stderr)
	}
	doc := readStoreDoc(t, path)
	if doc["handwritten"] != "keep" {
		t.Errorf("unknown key = %v, want it kept", doc["handwritten"])
	}
	connections, _ := doc["connections"].(map[string]any)
	dev, _ := connections["dev"].(map[string]any)
	if dev["url"] != "sqlite:///tmp/dev.db" || dev["driver"] != "sqlite" {
		t.Fatalf("connections.dev = %v, want the two written values", dev)
	}
	if doc["active"] != "dev" {
		t.Errorf("active = %v, want dev", doc["active"])
	}

	if _, stderr, code = run(t, "config", "unset", "connections.dev.driver"); code != dberr.CodeOK {
		t.Fatalf("unset code = %d (%q)", code, stderr)
	}
	doc = readStoreDoc(t, path)
	connections, _ = doc["connections"].(map[string]any)
	dev, _ = connections["dev"].(map[string]any)
	if _, kept := dev["driver"]; kept {
		t.Error("connections.dev.driver survived unset")
	}
	if dev["url"] != "sqlite:///tmp/dev.db" {
		t.Errorf("connections.dev.url = %v, want the sibling kept", dev["url"])
	}

	_, stderr, code = run(t, "config", "unset", "connections.dev.driver")
	if code != dberr.CodeOK {
		t.Fatalf("absent unset code = %d, want %d", code, dberr.CodeOK)
	}
	if !strings.Contains(stderr, "connections.dev.driver is not set") {
		t.Errorf("stderr = %q, want the absent-key notice", stderr)
	}
}

// TestConfigSetHonoursScopeFlags covers FR-008 at the file level: --local writes
// the project store, --global the user store, and both together write nothing.
func TestConfigSetHonoursScopeFlags(t *testing.T) {
	user := storeFile(t)
	local := filepath.Join(".jmdb", "config.toml")

	if _, stderr, code := run(t, "config", "set", "--local", "active=dev"); code != dberr.CodeOK {
		t.Fatalf("local code = %d (%q)", code, stderr)
	}
	if got := readStoreDoc(t, local)["active"]; got != "dev" {
		t.Errorf("local active = %v, want dev", got)
	}
	if _, err := os.Stat(user); err == nil {
		t.Error("--local wrote the user-level store too")
	}

	if _, stderr, code := run(t, "config", "set", "--global", "active=prod"); code != dberr.CodeOK {
		t.Fatalf("global code = %d (%q)", code, stderr)
	}
	if got := readStoreDoc(t, user)["active"]; got != "prod" {
		t.Errorf("global active = %v, want prod", got)
	}
	if got := readStoreDoc(t, local)["active"]; got != "dev" {
		t.Errorf("global write changed the local store: active = %v", got)
	}

	stdout, stderr, code := run(t, "config", "set", "--global", "--local", "active=both")
	if code != dberr.CodeUsage {
		t.Fatalf("conflict code = %d, want %d (%q)", code, dberr.CodeUsage, stderr)
	}
	if stdout != "" || !strings.Contains(stderr, "cannot be combined") {
		t.Errorf("conflict stdout %q stderr %q, want one usage line", stdout, stderr)
	}
}

// TestConfigUsageErrorsKeepTheJmdbExitCode covers the adapter joining jmdb's own
// error table: a malformed key is a usage failure, not a SQL one.
func TestConfigUsageErrorsKeepTheJmdbExitCode(t *testing.T) {
	storeFile(t)

	stdout, stderr, code := run(t, "config", "set", "connections..url=sqlite:///tmp/x.db")
	if code != dberr.CodeUsage {
		t.Fatalf("code = %d, want %d (%q)", code, dberr.CodeUsage, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty on a failure", stdout)
	}
	if !strings.HasPrefix(stderr, "error:usage|") {
		t.Errorf("stderr = %q, want jmdb's usage line", stderr)
	}
}
