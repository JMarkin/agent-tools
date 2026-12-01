package store_test

import (
	"os"
	"path/filepath"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
)

// setup isolates HOME and the working directory; JMDB_URL must not leak in.
func setup(t *testing.T) (home, cwd string) {
	t.Helper()
	home = t.TempDir()
	cwd = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("JMDB_URL", "")
	t.Chdir(cwd)
	realCwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	return home, realCwd
}

func TestPath(t *testing.T) {
	home, cwd := setup(t)
	local := filepath.Join(cwd, ".jmdb")
	global := filepath.Join(home, ".jmdb")

	if got, want := store.Path(), filepath.Join(local, "connections.json"); got != want {
		t.Fatalf("fresh Path() = %q, want %q", got, want)
	}
	if err := os.Mkdir(global, 0o755); err != nil {
		t.Fatalf("mkdir global: %v", err)
	}
	if got, want := store.Path(), filepath.Join(global, "connections.json"); got != want {
		t.Fatalf("global Path() = %q, want %q", got, want)
	}
	if err := os.Mkdir(local, 0o755); err != nil {
		t.Fatalf("mkdir local: %v", err)
	}
	if got, want := store.Path(), filepath.Join(local, "connections.json"); got != want {
		t.Fatalf("cwd-preferred Path() = %q, want %q", got, want)
	}
}

func TestSaveShapeAndActive(t *testing.T) {
	_, cwd := setup(t)

	if _, ok, err := store.Active(); ok || err != nil {
		t.Fatalf("Active() before save = ok:%v err:%v", ok, err)
	}
	if err := store.Save("dev", "sqlite:///tmp/app.db", "sqlite"); err != nil {
		t.Fatalf("Save: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(cwd, ".jmdb", "connections.json"))
	if err != nil {
		t.Fatalf("read store: %v", err)
	}
	want := `{
  "connections": {
    "dev": {
      "url": "sqlite:///tmp/app.db",
      "driver": "sqlite"
    }
  },
  "active": "dev"
}`
	if string(raw) != want {
		t.Errorf("stored json\n got: %s\nwant: %s", raw, want)
	}

	info, ok, err := store.Active()
	if err != nil || !ok {
		t.Fatalf("Active() = ok:%v err:%v", ok, err)
	}
	if info != (store.Info{Alias: "dev", URL: "sqlite:///tmp/app.db", Driver: "sqlite"}) {
		t.Errorf("Active() = %+v", info)
	}

	list, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list["dev"].URL != "sqlite:///tmp/app.db" {
		t.Errorf("List() = %+v", list)
	}

	if ok, err := store.SetActive("missing"); ok || err != nil {
		t.Errorf("SetActive(missing) = ok:%v err:%v", ok, err)
	}
	if err := store.Save("prod", "postgres://db/prod", "postgres"); err != nil {
		t.Fatalf("Save prod: %v", err)
	}
	if ok, err := store.SetActive("dev"); !ok || err != nil {
		t.Fatalf("SetActive(dev) = ok:%v err:%v", ok, err)
	}
	if info, _, _ := store.Active(); info.Alias != "dev" {
		t.Errorf("active alias = %q, want dev", info.Alias)
	}
}

func TestActiveEnvOverride(t *testing.T) {
	setup(t)
	if err := store.Save("dev", "sqlite:///tmp/app.db", "sqlite"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	t.Setenv("JMDB_URL", "postgresql://user@host/shop")

	info, ok, err := store.Active()
	if err != nil || !ok {
		t.Fatalf("Active() = ok:%v err:%v", ok, err)
	}
	want := store.Info{Alias: "env", URL: "postgresql://user@host/shop", Driver: "postgres"}
	if info != want {
		t.Errorf("Active() = %+v, want %+v", info, want)
	}
}
