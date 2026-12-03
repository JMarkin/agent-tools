package store_test

import (
	"os"
	"path/filepath"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
)

// setup isolates HOME, the XDG config dir and the working directory; JMDB_URL,
// JMDB_CONFIG and --config must not leak in either.
func setup(t *testing.T) (home, cwd string) {
	t.Helper()
	home = t.TempDir()
	cwd = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	t.Setenv("JMDB_URL", "")
	t.Setenv("JMDB_CONFIG", "")
	store.SetPath("")
	t.Cleanup(func() { store.SetPath("") })
	t.Chdir(cwd)
	realCwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	return home, realCwd
}

// seed writes a store file, creating its directory.
func seed(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// TestPath covers the search order: project, XDG, ~/.config, then the legacy ~/.jmdb.
func TestPath(t *testing.T) {
	home, _ := setup(t)
	project := filepath.Join(".jmdb", "connections.json")
	xdg := filepath.Join(home, "xdg", "jmdb", "connections.json")
	config := filepath.Join(home, ".config", "jmdb", "connections.json")
	legacy := filepath.Join(home, ".jmdb", "connections.json")

	if got := store.Path(); got != project {
		t.Fatalf("fresh Path() = %q, want %q", got, project)
	}
	for _, step := range []struct{ name, path string }{
		{"legacy", legacy},
		{"home config", config},
		{"xdg", xdg},
		{"project", project},
	} {
		seed(t, step.path, `{"connections":{}}`)
		if got := store.Path(); got != step.path {
			t.Errorf("Path() after seeding %s = %q, want %q", step.name, got, step.path)
		}
	}
}

// TestPathExplicitSources covers JMDB_CONFIG and --config outranking discovery.
func TestPathExplicitSources(t *testing.T) {
	_, cwd := setup(t)
	seed(t, filepath.Join(cwd, ".jmdb", "connections.json"), `{"connections":{}}`)

	envPath := filepath.Join(t.TempDir(), "env.json")
	seed(t, envPath, `{"connections":{}}`)
	t.Setenv("JMDB_CONFIG", envPath)
	if got := store.Path(); got != envPath {
		t.Errorf("Path() with JMDB_CONFIG = %q, want %q", got, envPath)
	}

	flagPath := filepath.Join(t.TempDir(), "flag.json")
	seed(t, flagPath, `{"connections":{}}`)
	store.SetPath(flagPath)
	if got := store.Path(); got != flagPath {
		t.Errorf("Path() with --config = %q, want %q", got, flagPath)
	}
}

// TestExplicitPathDoesNotFallThrough: a named file that is absent is reported, not
// silently replaced by a discovered one.
func TestExplicitPathDoesNotFallThrough(t *testing.T) {
	_, cwd := setup(t)
	seed(t, filepath.Join(cwd, ".jmdb", "connections.json"), `{"connections":{}}`)

	envMissing := filepath.Join(t.TempDir(), "absent.json")
	t.Setenv("JMDB_CONFIG", envMissing)
	assertExplicitMissing(t, envMissing)
	t.Setenv("JMDB_CONFIG", "")
	flagMissing := filepath.Join(t.TempDir(), "absent.json")
	store.SetPath(flagMissing)
	assertExplicitMissing(t, flagMissing)
}

// assertExplicitMissing checks the location keeps naming the absent explicit path.
func assertExplicitMissing(t *testing.T, path string) {
	t.Helper()
	location, err := store.Locate()
	if err != nil {
		t.Fatalf("Locate: %v", err)
	}
	if location.Path != path || !location.Explicit || !location.Missing {
		t.Fatalf("Locate() = %+v, want the missing explicit %q", location, path)
	}
	if got := store.Path(); got != path {
		t.Errorf("Path() = %q, want %q", got, path)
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

// storeBody is one active postgres connection, as the file holds it.
func storeBody(url string) string {
	return `{"connections":{"prod":{"url":"` + url + `","driver":"postgres"}},"active":"prod"}`
}

// TestActivePasswordFromEnv: a trusted store takes the alias password from the
// environment, for the active connection and for a named one.
func TestActivePasswordFromEnv(t *testing.T) {
	home, _ := setup(t)
	seed(t, filepath.Join(home, ".config", "jmdb", "connections.json"),
		storeBody("postgresql://user@db.example.com/shop"))
	t.Setenv("JMDB_PROD_PASSWORD", "envsecret")

	want := "postgresql://user:envsecret@db.example.com/shop"
	info, ok, err := store.Active()
	if err != nil || !ok {
		t.Fatalf("Active() = ok:%v err:%v", ok, err)
	}
	if info.URL != want {
		t.Errorf("Active() url = %q, want %q", info.URL, want)
	}
	conn, ok, err := store.Lookup("prod")
	if err != nil || !ok {
		t.Fatalf("Lookup() = ok:%v err:%v", ok, err)
	}
	if conn.URL != want {
		t.Errorf("Lookup() url = %q, want %q", conn.URL, want)
	}
	if list, err := store.List(); err != nil || list["prod"].URL != "postgresql://user@db.example.com/shop" {
		t.Errorf("List() = %+v err:%v, want the URL as written", list, err)
	}
}

// TestProjectPasswordIgnoresEnv: a store in the working directory can arrive with a
// cloned repository and must not receive the user's password.
func TestProjectPasswordIgnoresEnv(t *testing.T) {
	_, cwd := setup(t)
	seed(t, filepath.Join(cwd, ".jmdb", "connections.json"),
		storeBody("postgresql://user@db.example.com/shop"))
	t.Setenv("JMDB_PROD_PASSWORD", "envsecret")

	info, ok, err := store.Active()
	if err != nil || !ok {
		t.Fatalf("Active() = ok:%v err:%v", ok, err)
	}
	if want := "postgresql://user@db.example.com/shop"; info.URL != want {
		t.Errorf("Active() url = %q, want %q", info.URL, want)
	}
}

// TestURLPasswordBeatsEnv: a password written in the URL is the explicit source.
func TestURLPasswordBeatsEnv(t *testing.T) {
	home, _ := setup(t)
	want := "postgresql://user:filesecret@db.example.com/shop"
	seed(t, filepath.Join(home, ".config", "jmdb", "connections.json"), storeBody(want))
	t.Setenv("JMDB_PROD_PASSWORD", "envsecret")

	info, ok, err := store.Active()
	if err != nil || !ok {
		t.Fatalf("Active() = ok:%v err:%v", ok, err)
	}
	if info.URL != want {
		t.Errorf("Active() url = %q, want %q", info.URL, want)
	}
}

// TestRedact keeps a password out of stdout.
func TestRedact(t *testing.T) {
	if got, want := store.Redact("postgresql://user:s3cret@host/shop"), "postgresql://user:***@host/shop"; got != want {
		t.Errorf("Redact() = %q, want %q", got, want)
	}
	if got := store.Redact("sqlite:///tmp/app.db"); got != "sqlite:///tmp/app.db" {
		t.Errorf("Redact() = %q, want it unchanged", got)
	}
}

// TestWithoutPassword keeps the stored DSN usable: *** would be a real password.
func TestWithoutPassword(t *testing.T) {
	if got, want := store.WithoutPassword("postgresql://user:s3cret@host/shop"), "postgresql://user@host/shop"; got != want {
		t.Errorf("WithoutPassword() = %q, want %q", got, want)
	}
}
