package store_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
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

// readStore returns the store file's raw bytes, so a test can see what was written.
func readStore(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read store %s: %v", path, err)
	}
	return raw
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
	project := filepath.Join(".jmdb", "config.toml")
	xdg := filepath.Join(home, "xdg", "jmdb", "config.toml")
	config := filepath.Join(home, ".config", "jmdb", "config.toml")
	legacy := filepath.Join(home, ".jmdb", "config.toml")

	if got := store.Path(); got != project {
		t.Fatalf("fresh Path() = %q, want %q", got, project)
	}
	for _, step := range []struct{ name, path string }{
		{"legacy", legacy},
		{"home config", config},
		{"xdg", xdg},
		{"project", project},
	} {
		seed(t, step.path, "")
		if got := store.Path(); got != step.path {
			t.Errorf("Path() after seeding %s = %q, want %q", step.name, got, step.path)
		}
	}
}

// TestPathExplicitSources covers JMDB_CONFIG and --config outranking discovery.
func TestPathExplicitSources(t *testing.T) {
	_, cwd := setup(t)
	seed(t, filepath.Join(cwd, ".jmdb", "config.toml"), "")

	envPath := filepath.Join(t.TempDir(), "env.toml")
	seed(t, envPath, "")
	t.Setenv("JMDB_CONFIG", envPath)
	if got := store.Path(); got != envPath {
		t.Errorf("Path() with JMDB_CONFIG = %q, want %q", got, envPath)
	}

	flagPath := filepath.Join(t.TempDir(), "flag.toml")
	seed(t, flagPath, "")
	store.SetPath(flagPath)
	if got := store.Path(); got != flagPath {
		t.Errorf("Path() with --config = %q, want %q", got, flagPath)
	}
}

// TestExplicitPathDoesNotFallThrough: a named file that is absent is reported, not
// silently replaced by a discovered one.
func TestExplicitPathDoesNotFallThrough(t *testing.T) {
	_, cwd := setup(t)
	seed(t, filepath.Join(cwd, ".jmdb", "config.toml"), "")

	envMissing := filepath.Join(t.TempDir(), "absent.toml")
	t.Setenv("JMDB_CONFIG", envMissing)
	assertExplicitMissing(t, envMissing)
	t.Setenv("JMDB_CONFIG", "")
	flagMissing := filepath.Join(t.TempDir(), "absent.toml")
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

	raw, err := os.ReadFile(filepath.Join(cwd, ".jmdb", "config.toml"))
	if err != nil {
		t.Fatalf("read store: %v", err)
	}
	want := `active = 'dev'

[connections]
[connections.dev]
url = 'sqlite:///tmp/app.db'
driver = 'sqlite'
`
	if string(raw) != want {
		t.Errorf("stored toml\n got: %s\nwant: %s", raw, want)
	}

	info, ok, err := store.Active()
	if err != nil || !ok {
		t.Fatalf("Active() = ok:%v err:%v", ok, err)
	}
	if info != (store.Info{
		Alias:      "dev",
		URL:        "sqlite:///tmp/app.db",
		Driver:     "sqlite",
		ConfigPath: filepath.Join(".jmdb", "config.toml"),
	}) {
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

// storeBody is one active postgres connection, as a hand-written file holds it.
func storeBody(url string) string {
	return "active = \"prod\"\n\n[connections.prod]\nurl = \"" + url + "\"\ndriver = \"postgres\"\n"
}

// TestActivePasswordFromEnv: a trusted store takes the alias password from the
// environment, for the active connection and for a named one.
func TestActivePasswordFromEnv(t *testing.T) {
	home, _ := setup(t)
	seed(t, filepath.Join(home, ".config", "jmdb", "config.toml"),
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
	seed(t, filepath.Join(cwd, ".jmdb", "config.toml"),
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
	seed(t, filepath.Join(home, ".config", "jmdb", "config.toml"), storeBody(want))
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

// TestSaveReadOnlyRoundTrip: the flag reaches the file, the active connection and a
// named lookup.
func TestSaveReadOnlyRoundTrip(t *testing.T) {
	_, cwd := setup(t)
	path := filepath.Join(cwd, ".jmdb", "config.toml")

	if err := store.SaveReadOnly("prod", "postgres://db/prod", "postgres", true); err != nil {
		t.Fatalf("SaveReadOnly: %v", err)
	}
	if raw := readStore(t, path); !bytes.Contains(raw, []byte("readonly = true")) {
		t.Errorf("stored toml = %s, want a readonly key", raw)
	}

	want := store.Info{
		Alias:      "prod",
		URL:        "postgres://db/prod",
		Driver:     "postgres",
		ReadOnly:   true,
		ConfigPath: filepath.Join(".jmdb", "config.toml"),
	}
	info, ok, err := store.Active()
	if err != nil || !ok {
		t.Fatalf("Active() = ok:%v err:%v", ok, err)
	}
	if info != want {
		t.Errorf("Active() = %+v, want %+v", info, want)
	}

	conn, ok, err := store.Lookup("prod")
	if err != nil || !ok {
		t.Fatalf("Lookup() = ok:%v err:%v", ok, err)
	}
	if !conn.ReadOnly {
		t.Errorf("Lookup() ReadOnly = false, want true")
	}
}

// TestSaveOmitsReadOnlyKey: a writable connection writes no readonly key at all.
func TestSaveOmitsReadOnlyKey(t *testing.T) {
	_, cwd := setup(t)
	path := filepath.Join(cwd, ".jmdb", "config.toml")

	if err := store.Save("dev", "sqlite:///tmp/app.db", "sqlite"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if raw := readStore(t, path); bytes.Contains(raw, []byte("readonly")) {
		t.Errorf("stored toml = %s, want no readonly key", raw)
	}

	info, ok, err := store.Active()
	if err != nil || !ok {
		t.Fatalf("Active() = ok:%v err:%v", ok, err)
	}
	if info.ReadOnly {
		t.Errorf("Active() ReadOnly = true, want false")
	}
	conn, ok, err := store.Lookup("dev")
	if err != nil || !ok {
		t.Fatalf("Lookup() = ok:%v err:%v", ok, err)
	}
	if conn.ReadOnly {
		t.Errorf("Lookup() ReadOnly = true, want false")
	}
}

// TestOldFileResavesWithoutKey: a file written before the flag existed loads as
// writable and gains no key when it is saved again.
func TestOldFileResavesWithoutKey(t *testing.T) {
	home, _ := setup(t)
	path := filepath.Join(home, ".config", "jmdb", "config.toml")
	// Byte-identical to what the encoder writes, so the re-save can be compared at all;
	// the empty [connections] header is how go-toml prints a table before its children.
	old := `active = 'prod'

[connections]
[connections.prod]
url = 'postgres://db/prod'
driver = 'postgres'
`
	seed(t, path, old)

	info, ok, err := store.Active()
	if err != nil || !ok {
		t.Fatalf("Active() = ok:%v err:%v", ok, err)
	}
	if info.ReadOnly || info.ConfigPath != path {
		t.Errorf("Active() = %+v, want writable with config path %q", info, path)
	}

	if err := store.Save("prod", "postgres://db/prod", "postgres"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if raw := readStore(t, path); string(raw) != old {
		t.Errorf("re-saved toml\n got: %s\nwant: %s", raw, old)
	}
}

// TestActiveEnvReadOnlyZero: JMDB_URL has no stored entry, so both fields are empty.
func TestActiveEnvReadOnlyZero(t *testing.T) {
	setup(t)
	t.Setenv("JMDB_URL", "postgresql://user@host/shop")

	info, ok, err := store.Active()
	if err != nil || !ok {
		t.Fatalf("Active() = ok:%v err:%v", ok, err)
	}
	if info.ReadOnly || info.ConfigPath != "" {
		t.Errorf("Active() = %+v, want ReadOnly false and no config path", info)
	}
}

// fakeGit answers the ignore probe without a work tree.
func fakeGit(t *testing.T, state libconfig.GitState) {
	t.Helper()
	prev := libconfig.IgnoreState
	libconfig.IgnoreState = func(string, string) libconfig.GitState { return state }
	t.Cleanup(func() { libconfig.IgnoreState = prev })
}

// createNew mirrors the wizard: build the document, then publish it, so the
// store tests keep exercising the same password and ignore rules.
func createNew(path, rawURL, drv string) (bool, error) {
	body, keep, err := store.NewDocument(path, "prod", rawURL, drv)
	if err != nil {
		return false, err
	}
	if err := libconfig.WriteNew(path, body); err != nil {
		return false, err
	}
	return keep, nil
}

// TestCreateNewKeepsIgnoredPassword: a store git ignores may hold the password, and
// the ignore file covering the temp names comes with it.
func TestCreateNewKeepsIgnoredPassword(t *testing.T) {
	_, cwd := setup(t)
	fakeGit(t, libconfig.GitState{Ignored: true, InRepo: true})
	path := filepath.Join(cwd, ".jmdb", "config.toml")

	keep, err := createNew(path, "postgres://user:s3cret@db/shop", "postgres")
	if err != nil {
		t.Fatalf("CreateNew: %v", err)
	}
	if !keep {
		t.Errorf("CreateNew() kept password = false, want true")
	}
	if raw := string(readStore(t, path)); !strings.Contains(raw, "s3cret") {
		t.Errorf("store = %s, want the password kept", raw)
	}
	if ignore := string(readStore(t, filepath.Join(cwd, ".jmdb", ".gitignore"))); ignore != "config.toml*\n" {
		t.Errorf(".gitignore = %q, want the temp names ignored too", ignore)
	}
}

// TestCreateNewAddsStaleProjectIgnoreEntry: the interactive bootstrap shares the save path's
// rule, so a converted checkout does not get an unignored store.
func TestCreateNewAddsStaleProjectIgnoreEntry(t *testing.T) {
	_, cwd := setup(t)
	ignore := filepath.Join(cwd, ".jmdb", ".gitignore")
	seed(t, ignore, "connections.json*")
	path := filepath.Join(cwd, ".jmdb", "config.toml")

	if _, err := createNew(path, "sqlite:///tmp/app.db", "sqlite"); err != nil {
		t.Fatalf("CreateNew: %v", err)
	}
	if got, want := string(readStore(t, ignore)), "connections.json*\nconfig.toml*\n"; got != want {
		t.Errorf(".gitignore = %q, want %q", got, want)
	}
}

// TestCreateNewStripsPasswordWhenNotIgnored: inside a work tree that does not ignore
// the store, the password must not reach the file a commit would publish.
func TestCreateNewStripsPasswordWhenNotIgnored(t *testing.T) {
	_, cwd := setup(t)
	fakeGit(t, libconfig.GitState{InRepo: true})
	path := filepath.Join(cwd, ".jmdb", "config.toml")

	keep, err := createNew(path, "postgres://user:s3cret@db/shop", "postgres")
	if err != nil {
		t.Fatalf("CreateNew: %v", err)
	}
	if keep {
		t.Errorf("CreateNew() kept password = true, want false")
	}
	if raw := string(readStore(t, path)); strings.Contains(raw, "s3cret") {
		t.Errorf("store = %s, want the password dropped", raw)
	}
}

// TestCreateNewRefusesExistingStore keeps a failed bootstrap from replacing a store.
func TestCreateNewRefusesExistingStore(t *testing.T) {
	_, cwd := setup(t)
	dir := filepath.Join(cwd, ".jmdb")
	path := filepath.Join(dir, "config.toml")
	seed(t, filepath.Join(dir, ".gitignore"), "config.toml*\n")
	seed(t, path, "")

	if _, err := createNew(path, "postgres://db/prod", "postgres"); err == nil {
		t.Fatal("CreateNew() over an existing store = nil error, want a refusal")
	}
	if raw := string(readStore(t, path)); raw != "" {
		t.Errorf("store = %q, want it untouched", raw)
	}
}

// TestCreateNewReportsBlockedDirectory: a parent that is a file fails before any write.
func TestCreateNewReportsBlockedDirectory(t *testing.T) {
	_, cwd := setup(t)
	blocker := filepath.Join(cwd, "blocked")
	seed(t, blocker, "not a directory")

	if _, err := createNew(filepath.Join(blocker, "config.toml"), "postgres://db/prod", "postgres"); err == nil {
		t.Fatal("CreateNew() under a regular file = nil error, want a failure")
	}
}

// TestSaveWritesTOML pins the format contract: the saved bytes decode as TOML into
// the same fields and are not valid JSON.
func TestSaveWritesTOML(t *testing.T) {
	setup(t)
	if err := store.SaveReadOnly("prod", "postgres://db/prod", "postgres", true); err != nil {
		t.Fatalf("SaveReadOnly: %v", err)
	}
	raw := readStore(t, store.Path())
	if !bytes.Contains(raw, []byte("[connections.")) {
		t.Errorf("stored file = %s, want a [connections.<alias>] table", raw)
	}

	var doc struct {
		Connections map[string]struct {
			URL      string `toml:"url"`
			Driver   string `toml:"driver"`
			ReadOnly bool   `toml:"readonly"`
		} `toml:"connections"`
		Active *string `toml:"active"`
	}
	if err := toml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("toml.Unmarshal(%s): %v", raw, err)
	}
	conn, ok := doc.Connections["prod"]
	if !ok || conn.URL != "postgres://db/prod" || conn.Driver != "postgres" || !conn.ReadOnly {
		t.Errorf("decoded connection = %+v, want the saved url, driver and readonly flag", doc.Connections)
	}
	if doc.Active == nil || *doc.Active != "prod" {
		t.Errorf("decoded active = %v, want prod", doc.Active)
	}
	var asJSON map[string]any
	if err := json.Unmarshal(raw, &asJSON); err == nil {
		t.Errorf("stored file = %s, want it not to parse as JSON", raw)
	}
}

// TestLoadEmptyFile: a zero-byte store is no connections, not a parse failure.
func TestLoadEmptyFile(t *testing.T) {
	home, _ := setup(t)
	seed(t, filepath.Join(home, ".config", "jmdb", "config.toml"), "")

	list, err := store.List()
	if err != nil || len(list) != 0 {
		t.Fatalf("List() = %+v, err %v; want no connections and no error", list, err)
	}
	if _, ok, err := store.Active(); ok || err != nil {
		t.Errorf("Active() = ok:%v err:%v, want no connection and no error", ok, err)
	}
}

// TestLoadToleratesCommentAndUnknownKey: the store is hand-edited, so a comment, a
// blank line and a key a newer jmdb wrote must not break the read.
func TestLoadToleratesCommentAndUnknownKey(t *testing.T) {
	home, _ := setup(t)
	seed(t, filepath.Join(home, ".config", "jmdb", "config.toml"), `# shop database
active = "prod"

[connections.prod]
url = "postgresql://user@db.example.com/shop"
driver = "postgres"
zzz = 2
`)

	info, ok, err := store.Active()
	if err != nil || !ok {
		t.Fatalf("Active() = ok:%v err:%v", ok, err)
	}
	if info.Alias != "prod" || info.URL != "postgresql://user@db.example.com/shop" || info.Driver != "postgres" {
		t.Errorf("Active() = %+v, want the hand-written prod connection", info)
	}
}

// TestLoadRejectsJSONAtNewPath: a renamed old file is a parse error naming the file,
// and a failed load never rewrites it.
func TestLoadRejectsJSONAtNewPath(t *testing.T) {
	home, _ := setup(t)
	path := filepath.Join(home, ".config", "jmdb", "config.toml")
	body := `{"connections":{"prod":{"url":"postgres://db/prod"}},"active":"prod"}`
	seed(t, path, body)

	if _, _, err := store.Active(); err == nil || !strings.Contains(err.Error(), "parse "+path) {
		t.Fatalf("Active() error = %v, want a parse error naming %s", err, path)
	}
	if err := store.Save("dev", "sqlite:///tmp/app.db", "sqlite"); err == nil {
		t.Fatal("Save() over an unparseable store = nil error, want the parse error")
	}
	if raw := string(readStore(t, path)); raw != body {
		t.Errorf("store = %s, want it untouched", raw)
	}
}

// TestSaveAddsProjectIgnoreEntry: a converted checkout still lists only the old name,
// so the save appends the new glob once, on its own line.
func TestSaveAddsProjectIgnoreEntry(t *testing.T) {
	_, cwd := setup(t)
	ignore := filepath.Join(cwd, ".jmdb", ".gitignore")
	seed(t, ignore, "connections.json*")

	if err := store.Save("dev", "sqlite:///tmp/app.db", "sqlite"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if got, want := string(readStore(t, ignore)), "connections.json*\nconfig.toml*\n"; got != want {
		t.Errorf(".gitignore = %q, want %q", got, want)
	}
	if err := store.Save("dev", "sqlite:///tmp/app.db", "sqlite"); err != nil {
		t.Fatalf("second Save: %v", err)
	}
	if got := strings.Count(string(readStore(t, ignore)), "config.toml*"); got != 1 {
		t.Errorf(".gitignore = %q, want the entry added once", readStore(t, ignore))
	}
}

// TestSaveCreatesProjectIgnoreEntry: the first save in a fresh project installs the
// ignore file covering the store and its temp names.
func TestSaveCreatesProjectIgnoreEntry(t *testing.T) {
	_, cwd := setup(t)
	if err := store.Save("dev", "sqlite:///tmp/app.db", "sqlite"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if got, want := string(readStore(t, filepath.Join(cwd, ".jmdb", ".gitignore"))), "config.toml*\n"; got != want {
		t.Errorf(".gitignore = %q, want %q", got, want)
	}
}

// TestCreateNewReportsUnwritableDirectory leaves nothing behind when the ignore file
// cannot be written.
func TestCreateNewReportsUnwritableDirectory(t *testing.T) {
	_, cwd := setup(t)
	dir := filepath.Join(cwd, "readonly")
	if err := os.Mkdir(dir, 0o500); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	path := filepath.Join(dir, "config.toml")

	if _, err := createNew(path, "postgres://db/prod", "postgres"); err == nil {
		t.Fatal("CreateNew() in an unwritable directory = nil error, want a failure")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stat %s = %v, want no file written", path, err)
	}
}

// vaultBody is a trusted store whose URL is a reference, with the backend it reads.
func vaultBody(url string) string {
	return "active = \"prod\"\n\n[connections.prod]\nurl = \"" + url + "\"\ndriver = \"postgres\"\n" +
		"\n[vault]\naddress = \"http://127.0.0.1:1\"\nkv = 2\n"
}

// TestActiveResolvesAReference covers T009: a trusted store points its URL at a
// source and the command sees the resolved value.
func TestActiveResolvesAReference(t *testing.T) {
	home, _ := setup(t)
	seed(t, filepath.Join(home, ".config", "jmdb", "config.toml"),
		vaultBody("{{env:JMDB_TEST_REF_URL}}"))
	t.Setenv("JMDB_TEST_REF_URL", "postgresql://user@db.example.com/shop")

	info, ok, err := store.Active()
	if err != nil || !ok {
		t.Fatalf("Active() = ok:%v err:%v", ok, err)
	}
	if info.URL != "postgresql://user@db.example.com/shop" {
		t.Errorf("URL = %q, want the referenced value", info.URL)
	}
}

// TestActiveReportsAnUnresolvableReference covers FR-005: a reference that does
// not resolve fails loudly instead of becoming an empty URL.
func TestActiveReportsAnUnresolvableReference(t *testing.T) {
	home, _ := setup(t)
	seed(t, filepath.Join(home, ".config", "jmdb", "config.toml"),
		vaultBody("{{env:JMDB_TEST_ABSENT}}"))
	t.Setenv("JMDB_TEST_ABSENT", "")

	if _, _, err := store.Active(); err == nil {
		t.Fatal("Active() succeeded on a reference with no value")
	}
}

// TestActiveRefusesAReferenceInAnUntrustedStore covers FR-016: a config that
// arrived with a clone gets no keyring or vault secret.
func TestActiveRefusesAReferenceInAnUntrustedStore(t *testing.T) {
	home, cwd := setup(t)
	body := vaultBody("{{keyring:jmdb/prod}}")
	seed(t, filepath.Join(cwd, ".jmdb", "config.toml"), body)
	_ = home

	if _, _, err := store.Active(); err == nil {
		t.Fatal("Active() resolved a keyring reference from an untrusted store")
	}
}

func TestImportedConnectionsStayInTheirFile(t *testing.T) {
	setup(t)
	path := filepath.Join(".jmdb", "config.toml")
	hosts := filepath.Join(".jmdb", "hosts.toml")
	const body = `active = "prod"
[connections.prod]
url = "postgres://app@db/prod"
driver = "postgres"
readonly = true
[connections.other]
url = "sqlite:///tmp/other.db"
driver = "sqlite"
[vault]
address = "https://vault.example.com"
`
	seed(t, hosts, body)
	seed(t, path, `import = ["hosts.toml"]
custom = "keep"
[connections.prod]
url = "postgres://app@local/prod"
`)
	t.Setenv("JMDB_PROD_PASSWORD", "unused")
	info, ok, err := store.Active()
	if err != nil || !ok || info.URL != "postgres://app@local/prod" || !info.ReadOnly || info.Driver != "postgres" {
		t.Fatalf("Active() = %+v, %v, %v", info, ok, err)
	}
	if ok, err := store.SetActive("other"); err != nil || !ok {
		t.Fatalf("SetActive() = %v, %v", ok, err)
	}
	doc, err := libconfig.ReadDocument(path)
	if err != nil || doc["active"] != "other" || bytes.Contains(readStore(t, path), []byte("driver")) {
		t.Fatalf("SetActive copied imported fields or failed: %v", err)
	}
	if err := store.Save("prod", "sqlite:///tmp/new.db", "sqlite"); err != nil {
		t.Fatal(err)
	}
	conn, ok, err := store.Lookup("prod")
	if err != nil || !ok || conn.ReadOnly || conn.URL != "sqlite:///tmp/new.db" {
		t.Fatalf("Lookup() = %+v, %v, %v", conn, ok, err)
	}
	list, err := store.List()
	if err != nil || list["other"].Driver != "sqlite" {
		t.Fatalf("lost imported connection: %v", err)
	}
	doc, err = libconfig.ReadDocument(path)
	if err != nil || doc["custom"] != "keep" || doc["vault"] != nil || bytes.Contains(readStore(t, path), []byte("other")) {
		t.Fatalf("unexpected root after Save: %v", err)
	}
	if string(readStore(t, hosts)) != body {
		t.Fatal("import changed")
	}
}

func TestInvalidImportBlocksSave(t *testing.T) {
	setup(t)
	path := filepath.Join(".jmdb", "config.toml")
	seed(t, "outside.toml", storeBody("postgres://db/prod"))
	for _, name := range []string{"../outside.toml", "missing.toml"} {
		body := `import = ["` + name + `"]`
		seed(t, path, body)
		if err := store.Save("new", "sqlite:///tmp/new.db", "sqlite"); err == nil || string(readStore(t, path)) != body {
			t.Errorf("Save did not reject %q without writing", name)
		}
	}
}
