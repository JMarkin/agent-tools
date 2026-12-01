package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

// stubGit fakes the ignore probe: ignored is whether git covers the path, repo
// whether the directory is a work tree at all.
func stubGit(t *testing.T, ignored, repo bool) {
	t.Helper()
	prev := libconfig.IgnoreState
	libconfig.IgnoreState = func(string, string) libconfig.GitState {
		return libconfig.GitState{Ignored: ignored, InRepo: repo}
	}
	t.Cleanup(func() { libconfig.IgnoreState = prev })
}

// sample is a one-target config the writer accepts.
func sample() *Config {
	return &Config{
		Default: "unit",
		Targets: map[string]*Target{"unit": {
			Name:  "unit",
			URL:   "https://confluence.example.com",
			Token: "s3cr3t",
		}},
	}
}

// assertMode fails when path has another permission mode.
func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Fatalf("%s mode = %o, want %o", path, got, want)
	}
}

// assertNoTemp fails when a write-temp file survived.
func assertNoTemp(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir %s: %v", dir, err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".tmp-") {
			t.Fatalf("temp file %q left behind", entry.Name())
		}
	}
}

func TestWriteNewCreatesPrivateFiles(t *testing.T) {
	stubGit(t, true, true)
	dir := t.TempDir()
	path := filepath.Join(dir, ProjectDir, ProjectFile)
	written, err := WriteNew(path, sample())
	if err != nil {
		t.Fatalf("WriteNew: %v", err)
	}
	if !written {
		t.Fatal("token dropped although git ignores the path")
	}
	assertMode(t, path, 0o600)
	assertMode(t, filepath.Dir(path), 0o700)
	ignore, err := os.ReadFile(filepath.Join(filepath.Dir(path), ".gitignore"))
	if err != nil {
		t.Fatalf("read .gitignore: %v", err)
	}
	if string(ignore) != ProjectFile+"*\n" {
		t.Fatalf(".gitignore = %q, want the config glob", ignore)
	}
	assertNoTemp(t, filepath.Dir(path))
}

func TestWriteNewNeverReplaces(t *testing.T) {
	stubGit(t, true, true)
	path := filepath.Join(t.TempDir(), ProjectDir, ProjectFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	const original = "default = \"old\"\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := WriteNew(path, sample()); err == nil {
		t.Fatal("WriteNew replaced an existing config")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(body) != original {
		t.Fatalf("existing config = %q, want it untouched", body)
	}
}

func TestWriteNewRoundTrips(t *testing.T) {
	stubGit(t, true, true)
	path := filepath.Join(t.TempDir(), ProjectDir, ProjectFile)
	if _, err := WriteNew(path, sample()); err != nil {
		t.Fatalf("WriteNew: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	target, err := cfg.Pick("")
	if err != nil {
		t.Fatalf("Pick: %v", err)
	}
	t.Setenv(TokenEnv(target.Name), "")
	if err := target.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if target.Token != "s3cr3t" {
		t.Fatalf("token = %q, want it in the file", target.Token)
	}
}

func TestWriteNewDropsTokenWhenIgnoredIsUnknown(t *testing.T) {
	cases := []struct {
		name    string
		ignored bool
		repo    bool
		want    bool
	}{
		{"outside a repo", false, false, true},
		{"ignored in a repo", true, true, true},
		{"not ignored in a repo", false, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stubGit(t, tc.ignored, tc.repo)
			path := filepath.Join(t.TempDir(), ProjectDir, ProjectFile)
			written, err := WriteNew(path, sample())
			if err != nil {
				t.Fatalf("WriteNew: %v", err)
			}
			if written != tc.want {
				t.Fatalf("written = %v, want %v", written, tc.want)
			}
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			if hasToken := strings.Contains(string(body), "s3cr3t"); hasToken != tc.want {
				t.Fatalf("file has token = %v, want %v (%q)", hasToken, tc.want, body)
			}
		})
	}
}

func TestWriteNewCleansUpAfterFailure(t *testing.T) {
	stubGit(t, true, true)
	path := filepath.Join(t.TempDir(), ProjectDir, ProjectFile)
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if _, err := WriteNew(path, sample()); err == nil {
		t.Fatal("WriteNew wrote over a directory")
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != ProjectFile {
		t.Fatalf("leftovers = %v, want only %q", entries, ProjectFile)
	}
}
