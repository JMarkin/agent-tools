package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
)

// withEnv sets one variable for the test and restores it afterwards.
func withEnv(t *testing.T, key, value string) {
	t.Helper()
	old, had := os.LookupEnv(key)
	if err := os.Setenv(key, value); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if had {
			_ = os.Setenv(key, old)
			return
		}
		_ = os.Unsetenv(key)
	})
}

// clearGitHubEnv keeps the host's own variables out of the matrix.
func clearGitHubEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"JGET_GITHUB_TOKEN", "GITHUB_TOKEN", "JGET_GITHUB_HOST"} {
		withEnv(t, key, "")
	}
}

// githubResolved returns the resolved github entry, the one a read would use.
func githubResolved(t *testing.T, a *app) (fetch.Entry, bool) {
	t.Helper()
	entries, err := a.resolveCodeHosts()
	if err != nil {
		t.Fatalf("resolveCodeHosts: %v", err)
	}
	for _, e := range entries {
		if e.Kind == fetch.KindGitHub {
			return e, true
		}
	}
	return fetch.Entry{}, false
}

func TestGitHubCredentialPrecedence(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		cfg     GitHubConfig
		project GitHubConfig
		want    string
		host    string
		source  string
	}{
		{
			name:   "tool environment wins",
			env:    map[string]string{"JGET_GITHUB_TOKEN": "env-tool", "GITHUB_TOKEN": "env-generic"},
			cfg:    GitHubConfig{Token: "user"},
			want:   "env-tool",
			source: "env:JGET_GITHUB_TOKEN",
			host:   "github.com",
		},
		{
			name:   "generic environment is the fallback",
			env:    map[string]string{"GITHUB_TOKEN": "env-generic"},
			cfg:    GitHubConfig{Token: "user"},
			want:   "env-generic",
			source: "env:GITHUB_TOKEN",
			host:   "github.com",
		},
		{
			name:    "project beats user",
			project: GitHubConfig{Token: "project"},
			cfg:     GitHubConfig{Token: "user"},
			want:    "project",
			source:  "[github]",
			host:    "github.com",
		},
		{
			name:   "user is the last resort",
			cfg:    GitHubConfig{Token: "user", Host: "ghe.example.com"},
			want:   "user",
			source: "[github]",
			host:   "ghe.example.com",
		},
		{
			name:    "a section without a token declares no host",
			project: GitHubConfig{Host: "ghe.example.com"},
			cfg:     GitHubConfig{Token: "user"},
			want:    "user",
			source:  "[github]",
			host:    "github.com",
		},
		{
			name: "the environment pair takes its host from the variable",
			env:  map[string]string{"JGET_GITHUB_TOKEN": "env-tool", "JGET_GITHUB_HOST": "ghe.example.com"},
			want: "env-tool",
			host: "ghe.example.com", source: "env:JGET_GITHUB_TOKEN",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearGitHubEnv(t)
			for key, value := range tc.env {
				withEnv(t, key, value)
			}
			a := newTestApp(Config{GitHub: tc.cfg}, ProjectSettings{GitHub: tc.project})
			entry, ok := githubResolved(t, a)
			if !ok {
				t.Fatal("want a resolved github entry")
			}
			if entry.Token != tc.want || entry.Source != tc.source || entry.Base != "https://"+tc.host {
				t.Fatalf("entry = %+v, want token %q from %q for %q", entry, tc.want, tc.source, tc.host)
			}
		})
	}
}

// TestGitHubVendorTokenStaysOnItsHost covers F1: a GITHUB_TOKEN exported for
// github.com never answers for a GHES deployment unless the environment itself
// named that deployment, so a corporate host keeps its own file token.
func TestGitHubVendorTokenStaysOnItsHost(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		cfg     GitHubConfig
		project GitHubConfig
		want    string
		source  string
		host    string
	}{
		{
			name: "a GHES section keeps its file token",
			env:  map[string]string{"GITHUB_TOKEN": "env-generic"},
			cfg:  GitHubConfig{Token: "file-token", Host: "ghe.example.com"},
			want: "file-token", source: "[github]", host: "ghe.example.com",
		},
		{
			name: "a GHES section without a token sends none",
			env:  map[string]string{"GITHUB_TOKEN": "env-generic"},
			cfg:  GitHubConfig{Host: "ghe.example.com"},
			host: "ghe.example.com",
		},
		{
			name: "github.com takes the vendor token",
			env:  map[string]string{"GITHUB_TOKEN": "env-generic"},
			cfg:  GitHubConfig{Token: "file-token"},
			want: "env-generic", source: "env:GITHUB_TOKEN", host: "github.com",
		},
		{
			name: "JGET_GITHUB_HOST pairs the vendor token with the deployment",
			env:  map[string]string{"GITHUB_TOKEN": "env-generic", "JGET_GITHUB_HOST": "ghe.example.com"},
			cfg:  GitHubConfig{Token: "file-token"},
			want: "env-generic", source: "env:GITHUB_TOKEN", host: "ghe.example.com",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearGitHubEnv(t)
			for key, value := range tc.env {
				withEnv(t, key, value)
			}
			a := newTestApp(Config{GitHub: tc.cfg}, ProjectSettings{GitHub: tc.project})
			entry, ok := githubResolved(t, a)
			if !ok {
				t.Fatal("want a resolved github entry")
			}
			if entry.Token != tc.want || entry.Source != tc.source || entry.Base != "https://"+tc.host {
				t.Fatalf("entry = %+v, want token %q from %q for %q", entry, tc.want, tc.source, tc.host)
			}
		})
	}
}

func TestGitHubCredentialAbsent(t *testing.T) {
	clearGitHubEnv(t)
	a := newTestApp(Config{}, ProjectSettings{})
	entry, ok := githubResolved(t, a)
	if ok && entry.Token != "" {
		t.Fatalf("entry = %+v, want no token", entry)
	}
}

func TestGitHubTokenNeverPrinted(t *testing.T) {
	clearGitHubEnv(t)
	const sentinel = "sentinel-token-value"
	for _, gi := range []GitHubConfig{{Token: sentinel}, {Token: sentinel, Host: "ghe.example.com"}} {
		cfg := Config{GitHub: gi}
		rendered, err := cfg.Render()
		if err != nil {
			t.Fatalf("Render: %v", err)
		}
		if strings.Contains(rendered, sentinel) {
			t.Fatalf("--print-config leaked the token:\n%s", rendered)
		}
		if !strings.Contains(rendered, "REDACTED") {
			t.Fatalf("--print-config must mark the redaction:\n%s", rendered)
		}
	}
}

func TestGitHubConfigValidate(t *testing.T) {
	for _, host := range []string{"", "github.com", "ghe.example.com"} {
		if err := (GitHubConfig{Host: host}).validate(); err != nil {
			t.Fatalf("host %q must pass: %v", host, err)
		}
	}
	for _, host := range []string{"https://github.com", "github.com/", "git hub", "user@github.com"} {
		if err := (GitHubConfig{Host: host}).validate(); err == nil {
			t.Fatalf("host %q must be refused", host)
		}
	}
	if got := (GitHubConfig{}).host(); got != "github.com" {
		t.Fatalf("default host = %q", got)
	}
}

func TestProjectGitHubSectionStaysOutOfTheUserConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.toml")
	body := "[github]\ntoken = \"project\"\nhost = \"ghe.example.com\"\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{GitHub: GitHubConfig{Token: "user"}}
	project := LoadSettings(&cfg, path)
	if project.Refusal != "" {
		t.Fatalf("project file refused: %s", project.Refusal)
	}
	if project.GitHub.Token != "project" || project.GitHub.Host != "ghe.example.com" {
		t.Fatalf("project section = %+v", project.GitHub)
	}
	if cfg.GitHub.Token != "user" {
		t.Fatalf("the user token was overwritten: %+v", cfg.GitHub)
	}
}

func TestProjectGitHubSectionHonoursTrust(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.toml")
	body := "[github]\ntoken = \"project\"\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(Config{}, ProjectSettings{})
	a.cfgPath = path
	t.Chdir(dir)
	// A world-readable project file is refused, so its token never answers.
	project := LoadSettings(&a.cfg, path)
	if project.Refusal == "" || project.GitHub.Token != "" {
		t.Fatalf("an untrusted project file must be refused: %+v", project)
	}
}
