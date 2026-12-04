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

// sample is a one-target config the wizard's builder accepts.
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

// publish writes the body the way the shared wizard does.
func publish(t *testing.T, path string, cfg *Config) (string, bool) {
	t.Helper()
	body, keepToken, err := NewDocument(path, cfg)
	if err != nil {
		t.Fatalf("NewDocument: %v", err)
	}
	if err := libconfig.WriteNew(path, body); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return string(body), keepToken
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

func TestNewDocumentCreatesPrivateFiles(t *testing.T) {
	stubGit(t, true, true)
	path := filepath.Join(t.TempDir(), ProjectDir, ProjectFile)
	body, keepToken := publish(t, path, sample())
	if !keepToken {
		t.Fatal("token dropped although git ignores the path")
	}
	if !strings.Contains(body, "s3cr3t") {
		t.Fatalf("document = %q, want the token", body)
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
}

func TestNewDocumentRoundTrips(t *testing.T) {
	stubGit(t, true, true)
	path := filepath.Join(t.TempDir(), ProjectDir, ProjectFile)
	publish(t, path, sample())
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

func TestNewDocumentDropsTokenWhenIgnoredIsUnknown(t *testing.T) {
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
			body, keepToken := publish(t, path, sample())
			if keepToken != tc.want {
				t.Fatalf("keepToken = %v, want %v", keepToken, tc.want)
			}
			if hasToken := strings.Contains(body, "s3cr3t"); hasToken != tc.want {
				t.Fatalf("document has token = %v, want %v (%q)", hasToken, tc.want, body)
			}
		})
	}
}

func TestNewDocumentReportsABlockedDirectory(t *testing.T) {
	stubGit(t, true, true)
	blocker := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	if _, _, err := NewDocument(filepath.Join(blocker, ProjectFile), sample()); err == nil {
		t.Fatal("NewDocument under a regular file = nil error, want a failure")
	}
}
