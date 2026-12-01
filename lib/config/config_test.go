package config

import (
	"os"
	"path/filepath"
	"testing"
)

// tool is a fixture shaped like a real CLI's directories.
var tool = Tool{Project: ".jt", Dir: "jt", File: "config.toml", Env: "JT_CONFIG", Legacy: ".jt"}

// chdir moves into dir for the duration of the test.
func chdir(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

// isolate points home and XDG at a fresh temp tree.
func isolate(t *testing.T) (home, xdg string) {
	t.Helper()
	root := t.TempDir()
	home = filepath.Join(root, "home")
	xdg = filepath.Join(root, "xdg")
	work := filepath.Join(root, "work")
	for _, dir := range []string{home, xdg, work} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv(tool.Env, "")
	chdir(t, work)
	return home, xdg
}

// put creates a file with placeholder content.
func put(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLocatePrecedence(t *testing.T) {
	home, xdg := isolate(t)
	work, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	legacy := put(t, filepath.Join(home, ".jt", "config.toml"))
	homeCfg := put(t, filepath.Join(home, ".config", "jt", "config.toml"))
	xdgCfg := put(t, filepath.Join(xdg, "jt", "config.toml"))
	projectCfg := put(t, filepath.Join(work, ".jt", "config.toml"))
	projectRel := filepath.Join(".jt", "config.toml")
	explicit := put(t, filepath.Join(home, "named.toml"))

	cases := []struct {
		name     string
		explicit string
		want     string
		trusted  bool
	}{
		{"explicit wins over everything", explicit, explicit, true},
		{"project beats xdg and home", "", projectRel, false},
	}
	for _, tc := range cases {
		loc, err := Locate(tool, tc.explicit)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if loc.Path != tc.want {
			t.Errorf("%s: path = %q, want %q", tc.name, loc.Path, tc.want)
		}
		if loc.Trusted != tc.trusted {
			t.Errorf("%s: trusted = %v, want %v", tc.name, loc.Trusted, tc.trusted)
		}
	}

	// Drop the project file: XDG wins, then home, then the pre-XDG location.
	if err := os.Remove(projectCfg); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ drop, want string }{
		{xdgCfg, homeCfg},
		{homeCfg, legacy},
	} {
		if err := os.Remove(tc.drop); err != nil {
			t.Fatal(err)
		}
		loc, err := Locate(tool, "")
		if err != nil {
			t.Fatal(err)
		}
		if loc.Path != tc.want {
			t.Fatalf("path = %q, want %q", loc.Path, tc.want)
		}
		if !loc.Trusted {
			t.Errorf("%q must be trusted", loc.Path)
		}
	}
}

// TestLocateExplicitMissingStaysPut covers the rule an explicit path never falls
// through to a discovered file.
func TestLocateExplicitMissingStaysPut(t *testing.T) {
	isolate(t)
	put(t, filepath.Join(".jt", "config.toml"))

	loc, err := Locate(tool, "named.toml")
	if err != nil {
		t.Fatalf("a missing explicit file is not an error: %v", err)
	}
	if loc.Path != "named.toml" || !loc.Missing || !loc.Explicit {
		t.Fatalf("loc = %+v, want the explicit path, missing", loc)
	}
}

func TestLocateEnvNamesTheFile(t *testing.T) {
	isolate(t)
	named := put(t, filepath.Join(os.TempDir(), "env-named.toml"))
	t.Cleanup(func() { _ = os.Remove(named) })
	t.Setenv(tool.Env, named)

	loc, err := Locate(tool, "")
	if err != nil {
		t.Fatal(err)
	}
	if loc.Path != named || !loc.Explicit || loc.Missing {
		t.Fatalf("loc = %+v, want the env path, explicit, present", loc)
	}
}

func TestLocateNoCandidatesPointsAtProject(t *testing.T) {
	isolate(t)
	loc, err := Locate(tool, "")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(".jt", "config.toml")
	if loc.Path != want || !loc.Missing || loc.Explicit {
		t.Fatalf("loc = %+v, want %s missing and not explicit", loc, want)
	}
}

func TestLocateRejectsNonRegular(t *testing.T) {
	isolate(t)
	if err := os.MkdirAll(filepath.Join(".jt", "config.toml"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Locate(tool, ""); err == nil {
		t.Fatal("a directory at the config path must be an error")
	}
}

func TestWriteNewNeverReplaces(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "config.toml")

	if err := WriteNew(path, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := WriteNew(path, []byte("second")); err == nil {
		t.Fatal("an existing config must never be replaced")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "first" {
		t.Fatalf("content = %q, want the original", got)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("a failed write left %d entries, want only the config", len(entries))
	}
}

func TestSecretAllowedNeedsBothPathsIgnored(t *testing.T) {
	old := IgnoreState
	t.Cleanup(func() { IgnoreState = old })

	cases := []struct {
		name       string
		dest, temp bool
		inRepo     bool
		want       bool
	}{
		{"outside a work tree", false, false, false, true},
		{"both ignored", true, true, true, true},
		{"dest ignored, temp not", true, false, true, false},
		{"nothing ignored", false, false, true, false},
	}
	for _, tc := range cases {
		IgnoreState = func(_, path string) GitState {
			if filepath.Ext(path) == ".tmp-probe" {
				return GitState{Ignored: tc.temp, InRepo: tc.inRepo}
			}
			return GitState{Ignored: tc.dest, InRepo: tc.inRepo}
		}
		got, _ := SecretAllowed("config.toml")
		if got != tc.want {
			t.Errorf("%s: allowed = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestEnsureIgnoreFileKeepsExisting(t *testing.T) {
	dir := t.TempDir()
	created, err := EnsureIgnoreFile(dir, TempNameShape("config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("the first call must create the file")
	}
	again, err := EnsureIgnoreFile(dir, "other*")
	if err != nil {
		t.Fatal(err)
	}
	if again {
		t.Fatal("an existing ignore file must not be rewritten")
	}
	body, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "config.toml*\n" {
		t.Fatalf("body = %q, want the original glob", body)
	}
}

func TestEnvName(t *testing.T) {
	cases := []struct{ tool, name, want string }{
		{"jconf", "work", "JCONF_WORK_TOKEN"},
		{"jmmail", "work-1.eu", "JMMMAIL_WORK_1_EU_PASSWORD"},
	}
	for _, tc := range cases {
		place := Tool{Dir: tc.tool}
		if tc.tool == "jmmail" {
			place.Prefix = "JMMMAIL"
		}
		kind := "TOKEN"
		if tc.tool == "jmmail" {
			kind = "PASSWORD"
		}
		if got := EnvName(place, tc.name, kind); got != tc.want {
			t.Errorf("EnvName(%q, %q) = %q, want %q", tc.tool, tc.name, got, tc.want)
		}
	}
}
