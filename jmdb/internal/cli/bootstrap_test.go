package cli_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

// fakeTerminal makes the CLI believe a controlling terminal answers with lines.
// An exhausted queue answers EOF, the way a closed terminal does.
func fakeTerminal(t *testing.T, lines ...string) {
	t.Helper()
	prevPromptable, prevOpen := libconfig.Promptable, libconfig.OpenConsole
	libconfig.Promptable = func() bool { return true }
	libconfig.OpenConsole = func(io.Writer) (*libconfig.Console, error) {
		return &libconfig.Console{Line: func() (string, error) {
			if len(lines) == 0 {
				return "", io.EOF
			}
			next := lines[0]
			lines = lines[1:]
			return next, nil
		}}, nil
	}
	t.Cleanup(func() { libconfig.Promptable, libconfig.OpenConsole = prevPromptable, prevOpen })
}

// fakeGit answers the ignore probe without a repository on disk.
func fakeGit(t *testing.T, state libconfig.GitState) {
	t.Helper()
	prev := libconfig.IgnoreState
	libconfig.IgnoreState = func(_, _ string) libconfig.GitState { return state }
	t.Cleanup(func() { libconfig.IgnoreState = prev })
}

// storeBody reads the written connections file.
func storeBody(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(".jmdb", "connections.json"))
	if err != nil {
		t.Fatalf("read store: %v", err)
	}
	return string(raw)
}

// TestBootstrapWritesAndContinues covers the missing-config flow: ask, write, and
// run the command that needed the connection.
func TestBootstrapWritesAndContinues(t *testing.T) {
	setup(t)
	url := sqliteURL(t, "boot.db")
	fakeTerminal(t, url, "boot")

	stdout, stderr, code := run(t, "status")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if want := "boot|sqlite|" + url + "\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if !strings.Contains(stderr, "wrote .jmdb/connections.json") {
		t.Errorf("stderr = %q, want the written path", stderr)
	}
	if body := storeBody(t); !strings.Contains(body, `"active": "boot"`) {
		t.Errorf("store = %s, want the typed alias active", body)
	}
}

// TestBootstrapCancelled covers Ctrl-C and EOF: usage code, nothing written.
func TestBootstrapCancelled(t *testing.T) {
	setup(t)
	fakeTerminal(t)

	stdout, stderr, code := run(t, "status")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	if !strings.Contains(stderr, "setup canceled") {
		t.Errorf("stderr = %q, want the cancel line", stderr)
	}
	if _, err := os.Stat(filepath.Join(".jmdb", "connections.json")); !os.IsNotExist(err) {
		t.Errorf("stat store = %v, want it absent", err)
	}
}

// TestBootstrapStripsPasswordWhenNotIgnored: a file git would publish keeps the
// user and host, and points at the environment and the keychain instead.
func TestBootstrapStripsPasswordWhenNotIgnored(t *testing.T) {
	setup(t)
	fakeGit(t, libconfig.GitState{InRepo: true})
	fakeTerminal(t, "postgresql://user:hunter2@db.example.com/shop", "prod")

	stdout, stderr, code := run(t, "status")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	url := "postgresql://user@db.example.com/shop"
	if want := "prod|postgres|" + url + "\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if body := storeBody(t); !strings.Contains(body, url) || strings.Contains(body, "hunter2") {
		t.Errorf("store = %s, want the password stripped", body)
	}
	if strings.Contains(stderr, "hunter2") {
		t.Errorf("stderr = %q, want no password", stderr)
	}
	for _, want := range []string{"JMDB_PROD_PASSWORD", "keychain"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want it to name %q", stderr, want)
		}
	}
}

// TestBootstrapKeepsPasswordOutsideRepo: nothing can be committed in a plain
// directory, so the typed password stays.
func TestBootstrapKeepsPasswordOutsideRepo(t *testing.T) {
	setup(t)
	fakeGit(t, libconfig.GitState{})
	fakeTerminal(t, "postgresql://user:hunter2@db.example.com/shop", "prod")

	_, stderr, code := run(t, "status")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if body := storeBody(t); !strings.Contains(body, "postgresql://user:hunter2@db.example.com/shop") {
		t.Errorf("store = %s, want the password kept", body)
	}
	if strings.Contains(stderr, "not git-ignored") {
		t.Errorf("stderr = %q, want no ignore hint", stderr)
	}
}

// TestConfigFlagSelectsStore covers --config: it wins over the project file and an
// absent one is reported instead of falling through.
func TestConfigFlagSelectsStore(t *testing.T) {
	setup(t)
	url := sqliteURL(t, "flag.db")
	path := filepath.Join(t.TempDir(), "custom.json")

	if _, stderr, code := run(t, "connect", url, "--as", "flagged", "--config", path); code != 0 {
		t.Fatalf("connect --config: code = %d, stderr = %q", code, stderr)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if _, err := os.Stat(filepath.Join(".jmdb", "connections.json")); !os.IsNotExist(err) {
		t.Errorf("project store written despite --config: %v", err)
	}

	stdout, stderr, code := run(t, "status", "--config", path)
	if code != 0 {
		t.Fatalf("status --config: code = %d, stderr = %q", code, stderr)
	}
	if want := "flagged|sqlite|" + url + "\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}

	absent := filepath.Join(t.TempDir(), "absent.json")
	_, stderr, code = run(t, "status", "--config", absent)
	if code != 3 {
		t.Fatalf("status --config absent: code = %d, want 3", code)
	}
	if want := "error:no_conn|no config at " + absent + "\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}

	_, stderr, code = run(t, "status", "--config", "")
	if code != 2 || !strings.Contains(stderr, "--config needs a path") {
		t.Errorf("empty --config: code = %d, stderr = %q", code, stderr)
	}
}

// TestJMDBConfigEnvSelectsStore covers the environment source of the search order.
func TestJMDBConfigEnvSelectsStore(t *testing.T) {
	setup(t)
	url := sqliteURL(t, "env.db")
	path := filepath.Join(t.TempDir(), "env.json")
	t.Setenv("JMDB_CONFIG", path)

	if _, stderr, code := run(t, "connect", url, "--as", "fromenv"); code != 0 {
		t.Fatalf("connect: code = %d, stderr = %q", code, stderr)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if stdout, _, _ := run(t, "status"); stdout != "fromenv|sqlite|"+url+"\n" {
		t.Errorf("stdout = %q", stdout)
	}
}
