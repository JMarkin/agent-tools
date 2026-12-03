package config

import (
	"os"
	"path/filepath"
	"testing"
)

// scratch moves the process into a temp dir and clears every config candidate.
func scratch(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv(EnvPath, "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg"))
	t.Setenv("HOME", filepath.Join(dir, "home"))
	return dir
}

// seed creates a config file at path.
func seed(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte("default = \"unit\"\n"), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestLocateExplicit(t *testing.T) {
	dir := scratch(t)
	path := filepath.Join(dir, "custom.toml")
	seed(t, path)
	loc, err := Locate(path)
	if err != nil {
		t.Fatalf("Locate: %v", err)
	}
	if loc.Path != path || !loc.Explicit || loc.Missing || !loc.Trusted {
		t.Fatalf("Locate = %+v, want the explicit, trusted path", loc)
	}
}

func TestLocateExplicitMissing(t *testing.T) {
	dir := scratch(t)
	seed(t, filepath.Join(dir, ".jconf", ProjectFile))
	path := filepath.Join(dir, "absent.toml")
	loc, err := Locate(path)
	if err != nil {
		t.Fatalf("Locate: %v", err)
	}
	if loc.Path != path || !loc.Explicit || !loc.Missing {
		t.Fatalf("Locate = %+v, want explicit+missing without falling back to the project file", loc)
	}
}

func TestLocateProjectBeatsHome(t *testing.T) {
	dir := scratch(t)
	seed(t, filepath.Join(dir, "home", ".config", "jconf", ProjectFile))
	seed(t, filepath.Join(dir, "xdg", "jconf", ProjectFile))
	seed(t, filepath.Join(dir, ProjectDir, ProjectFile))
	loc, err := Locate("")
	if err != nil {
		t.Fatalf("Locate: %v", err)
	}
	if want := filepath.Join(ProjectDir, ProjectFile); loc.Path != want || loc.Explicit || loc.Missing || loc.Trusted {
		t.Fatalf("Locate = %+v, want the untrusted %q", loc, want)
	}
}

func TestLocateXDG(t *testing.T) {
	dir := scratch(t)
	seed(t, filepath.Join(dir, "home", ".config", "jconf", ProjectFile))
	xdg := filepath.Join(dir, "xdg", "jconf", ProjectFile)
	seed(t, xdg)
	loc, err := Locate("")
	if err != nil {
		t.Fatalf("Locate: %v", err)
	}
	if loc.Path != xdg || loc.Missing || !loc.Trusted {
		t.Fatalf("Locate = %+v, want the trusted %q", loc, xdg)
	}
}

func TestLocateHome(t *testing.T) {
	dir := scratch(t)
	home := filepath.Join(dir, "home", ".config", "jconf", ProjectFile)
	seed(t, home)
	loc, err := Locate("")
	if err != nil {
		t.Fatalf("Locate: %v", err)
	}
	if loc.Path != home || loc.Missing || !loc.Trusted {
		t.Fatalf("Locate = %+v, want the trusted %q", loc, home)
	}
}

func TestLocateMissingUsesProjectPath(t *testing.T) {
	scratch(t)
	loc, err := Locate("")
	if err != nil {
		t.Fatalf("Locate: %v", err)
	}
	want := filepath.Join(ProjectDir, ProjectFile)
	if loc.Path != want || loc.Explicit || !loc.Missing {
		t.Fatalf("Locate = %+v, want creatable %q", loc, want)
	}
}

func TestLocateRejectsNonRegularCandidate(t *testing.T) {
	dir := scratch(t)
	if err := os.MkdirAll(filepath.Join(dir, ProjectDir, ProjectFile), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if _, err := Locate(""); err == nil {
		t.Fatal("Locate accepted a directory as the config file")
	}
}

func TestLocateUnresolvableCwd(t *testing.T) {
	dir := t.TempDir()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(orig) }()
	// Unreadable, not deleted: Darwin keeps reporting a cwd that was removed.
	if err := os.Chmod(dir, 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	defer func() { _ = os.Chmod(dir, 0o700) }()
	if _, err := os.Getwd(); err == nil {
		t.Skip("cwd stays readable, probably running as root")
	}
	if _, err := Locate(""); err == nil {
		t.Fatal("Locate hid a working-directory failure as a missing config")
	}
}
