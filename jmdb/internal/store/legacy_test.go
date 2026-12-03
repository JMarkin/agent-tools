package store_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
)

// legacyBody is a previous-format store with a password, so a refusal that quoted it
// would be visible.
const legacyBody = `{"connections":{"prod":{"url":"postgres://user:s3cret@db/shop"}},"active":"prod"}`

// refusal runs a store read an old-format file must block and returns the message.
func refusal(t *testing.T) string {
	t.Helper()
	_, ok, err := store.Active()
	if ok {
		t.Fatal("Active() = ok:true, want the legacy refusal")
	}
	if !errors.Is(err, store.ErrLegacyStore) {
		t.Fatalf("Active() error = %v, want errors.Is(err, ErrLegacyStore)", err)
	}
	if strings.Contains(err.Error(), "\n") {
		t.Errorf("refusal = %q, want one line", err)
	}
	return err.Error()
}

// TestLegacyRefusedInProjectDir: an old store where jmdb searches first blocks the read
// and creates nothing in its place.
func TestLegacyRefusedInProjectDir(t *testing.T) {
	_, cwd := setup(t)
	path := filepath.Join(cwd, ".jmdb", "connections.json")
	seed(t, path, legacyBody)

	if got := refusal(t); !strings.Contains(got, filepath.Join(".jmdb", "connections.json")) {
		t.Errorf("refusal = %q, want it to name the old file", got)
	}
	if raw := string(readStore(t, path)); raw != legacyBody {
		t.Errorf("old store = %s, want it untouched", raw)
	}
	entries, err := os.ReadDir(filepath.Join(cwd, ".jmdb"))
	if err != nil {
		t.Fatalf("read .jmdb: %v", err)
	}
	if len(entries) != 1 {
		t.Errorf(".jmdb holds %v, want only the old store", entries)
	}
}

// TestLegacyRefusedInHomeDir: an old store in the legacy home directory is named too, so
// the operator learns which file to convert.
func TestLegacyRefusedInHomeDir(t *testing.T) {
	home, _ := setup(t)
	path := filepath.Join(home, ".jmdb", "connections.json")
	seed(t, path, legacyBody)

	if got := refusal(t); !strings.Contains(got, path) {
		t.Errorf("refusal = %q, want it to name %q", got, path)
	}
}

// TestLegacyIgnoredBesideNewStore: the operator already converted, so a leftover old file
// in the same directory raises nothing.
func TestLegacyIgnoredBesideNewStore(t *testing.T) {
	_, cwd := setup(t)
	seed(t, filepath.Join(cwd, ".jmdb", "connections.json"), legacyBody)
	seed(t, filepath.Join(cwd, ".jmdb", "config.toml"), storeBody("sqlite:///tmp/app.db"))

	info, ok, err := store.Active()
	if err != nil || !ok {
		t.Fatalf("Active() = ok:%v err:%v, want the new-format store", ok, err)
	}
	if info.ConfigPath != filepath.Join(".jmdb", "config.toml") {
		t.Errorf("Active() config path = %q, want the new-format file", info.ConfigPath)
	}
}

// TestLegacyIgnoredBelowNewStore: an old file at a lower precedence than the resolved new
// store is not a reason to block a working store.
func TestLegacyIgnoredBelowNewStore(t *testing.T) {
	home, _ := setup(t)
	seed(t, filepath.Join(home, ".jmdb", "connections.json"), legacyBody)
	seed(t, filepath.Join(home, ".config", "jmdb", "config.toml"), storeBody("sqlite:///tmp/app.db"))

	if _, ok, err := store.Active(); err != nil || !ok {
		t.Fatalf("Active() = ok:%v err:%v, want the new-format store", ok, err)
	}
}

// TestExplicitNamedFileAccepted: an explicit path is never probed, so any other name is
// read as the store.
func TestExplicitNamedFileAccepted(t *testing.T) {
	_, cwd := setup(t)
	path := filepath.Join(cwd, "mine.toml")
	seed(t, path, storeBody("sqlite:///tmp/app.db"))
	store.SetPath(path)

	info, ok, err := store.Active()
	if err != nil || !ok {
		t.Fatalf("Active() = ok:%v err:%v, want the explicit store", ok, err)
	}
	if info.ConfigPath != path {
		t.Errorf("Active() config path = %q, want %q", info.ConfigPath, path)
	}
}

// TestExplicitLegacyFileRefused: the old name passed by hand is refused, not parsed.
func TestExplicitLegacyFileRefused(t *testing.T) {
	_, cwd := setup(t)
	path := filepath.Join(cwd, "connections.json")
	seed(t, path, legacyBody)
	store.SetPath(path)

	if got := refusal(t); !strings.Contains(got, path) {
		t.Errorf("refusal = %q, want it to name %q", got, path)
	}
}

// TestExplicitMissingPathStaysMissing: the legacy probe must never turn a named absent
// file into a refusal or a discovered store.
func TestExplicitMissingPathStaysMissing(t *testing.T) {
	_, cwd := setup(t)
	seed(t, filepath.Join(cwd, ".jmdb", "connections.json"), legacyBody)
	path := filepath.Join(cwd, "absent.toml")
	store.SetPath(path)

	location, err := store.Locate()
	if err != nil {
		t.Fatalf("Locate: %v", err)
	}
	if location.Path != path || !location.Missing {
		t.Fatalf("Locate() = %+v, want the missing explicit %q", location, path)
	}
	if _, ok, err := store.Active(); ok || err != nil {
		t.Errorf("Active() = ok:%v err:%v, want no connection and no refusal", ok, err)
	}
}

// TestLegacyRefusalText pins the conversion steps: the file moves aside before the alias
// is re-added, because the refusal blocks that very command.
func TestLegacyRefusalText(t *testing.T) {
	_, cwd := setup(t)
	path := filepath.Join(".jmdb", "connections.json")
	seed(t, filepath.Join(cwd, path), legacyBody)

	got := refusal(t)
	steps := []string{path, "move it aside", `"jmdb connect <url> --as <alias>"`, "--readonly", "delete it"}
	previous := -1
	for _, step := range steps {
		at := strings.Index(got, step)
		if at < 0 {
			t.Fatalf("refusal = %q, want it to contain %q", got, step)
		}
		if at < previous {
			t.Errorf("refusal = %q, want %q after the previous step", got, step)
		}
		previous = at
	}
	for _, leak := range []string{"s3cret", "://"} {
		if strings.Contains(got, leak) {
			t.Errorf("refusal = %q, want no %q from the file", got, leak)
		}
	}
}
