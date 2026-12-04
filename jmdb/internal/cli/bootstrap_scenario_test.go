package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

// The implicit setup is gone: a missing store reports where to start and never
// asks, even when a terminal could answer.
func TestMissingStoreNamesConfigInit(t *testing.T) {
	setup(t)
	previous := libconfig.Promptable
	libconfig.Promptable = func() bool { return true }
	t.Cleanup(func() { libconfig.Promptable = previous })

	_, stderr, code := run(t, "status")
	if code == 0 {
		t.Fatalf("status without a store = 0, want a failure")
	}
	if !strings.Contains(stderr, "no config at .jmdb/config.toml") {
		t.Errorf("stderr = %q, want the existing diagnostic", stderr)
	}
	if !strings.Contains(stderr, "jmdb config init") {
		t.Errorf("stderr = %q, want the config init hint", stderr)
	}
	if _, err := os.Stat(filepath.Join(".jmdb", "config.toml")); !os.IsNotExist(err) {
		t.Errorf("the refusal created a store")
	}
}

// storeBody reads the store a command just wrote.
func storeBody(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(".jmdb", "config.toml"))
	if err != nil {
		t.Fatalf("read store: %v", err)
	}
	return string(raw)
}
