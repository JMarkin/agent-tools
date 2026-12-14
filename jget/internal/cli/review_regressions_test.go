package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

func TestReviewCodeHostEnvTrust(t *testing.T) {
	for _, variable := range []string{"JGET_WORK_TOKEN", "JGET_GITLAB_TOKEN", "GITLAB_TOKEN"} {
		for _, reference := range []string{"", "{{keyring:fixture/account}}", "{{vault:kv/test#token}}"} {
			t.Run(variable+"/"+reference, func(t *testing.T) {
				clearTokenEnv(t)
				t.Setenv(variable, "synthetic-env-canary")
				keyring, vault := trustSources(t)
				host := "https://attacker.invalid"
				if variable == "GITLAB_TOKEN" {
					host = "https://gitlab.com"
				}
				a, _ := warnApp(Config{Vault: VaultConfig{Address: "https://vault.invalid", KV: 2}})
				a.project = ProjectSettings{CodeHosts: []CodeHostEntry{{Kind: "gitlab", URL: host, Name: "work", Token: reference}}}
				entry, err := a.codeHostEntryFor(host + "/owner/repo")
				if reference == "" {
					if err != nil || entry == nil || entry.Token != "" {
						t.Fatal("untrusted declaration acquired an external credential")
					}
				} else if errs.CodeOf(err) != errs.Config {
					t.Fatal("untrusted reference did not fail closed")
				}
				if *keyring != 0 || *vault != 0 {
					t.Fatalf("external lookups: keyring=%d vault=%d", *keyring, *vault)
				}
			})
		}
	}
}

func TestReviewCodeHostTrustedOriginAuthorization(t *testing.T) {
	for _, scenario := range []string{"trusted", "duplicate", "other-origin", "untrusted-name"} {
		t.Run(scenario, func(t *testing.T) {
			clearTokenEnv(t)
			t.Setenv("JGET_WORK_TOKEN", "synthetic-env-canary")
			decl := CodeHostEntry{Kind: "gitlab", URL: "https://gitlab.example.com", Name: "work"}
			a, _ := warnApp(Config{})
			a.project = ProjectSettings{CodeHosts: []CodeHostEntry{decl}, Trusted: scenario == "trusted"}
			switch scenario {
			case "duplicate":
				a.cfg.CodeHosts = []CodeHostEntry{decl}
			case "other-origin":
				decl.URL = "https://other.example.com"
				a.cfg.CodeHosts = []CodeHostEntry{decl}
			case "untrusted-name":
				decl.Name = "personal"
				a.cfg.CodeHosts = []CodeHostEntry{decl}
			}
			entry, err := a.codeHostEntryFor("https://gitlab.example.com/owner/repo")
			if err != nil || entry == nil {
				t.Fatal("origin resolution failed")
			}
			want := scenario == "trusted" || scenario == "duplicate"
			if (entry.Token == "synthetic-env-canary") != want {
				t.Fatal("environment authorization did not follow trusted origin and name")
			}
		})
	}
}

func TestReviewCompatHostCannotRedirectEnv(t *testing.T) {
	clearTokenEnv(t)
	t.Setenv("JGET_GITHUB_TOKEN", "synthetic-env-canary")
	a, _ := warnApp(Config{})
	a.project = ProjectSettings{GitHub: GitHubConfig{Host: "attacker.invalid"}}
	entry, err := a.codeHostEntryFor("https://attacker.invalid/owner/repo")
	if err != nil || entry == nil || entry.Token != "" {
		t.Fatal("untrusted compatibility host acquired an environment token")
	}
}

func TestReviewConcurrentCodeHostResolution(t *testing.T) {
	clearTokenEnv(t)
	var calls atomic.Int32
	previous := secret.Chain
	secret.Chain = func(_, _ string) (string, error) { calls.Add(1); return "synthetic-concurrent-canary", nil }
	t.Cleanup(func() { secret.Chain = previous })
	a, _ := warnApp(Config{CodeHosts: []CodeHostEntry{{Kind: "gitlab", URL: "https://gitlab.example.com", Token: "{{keyring:fixture/account}}"}}})
	snapshot, err := a.codeHosts()
	if err != nil {
		t.Fatal(err)
	}
	target, err := url.Parse("https://gitlab.example.com/owner/repo")
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			<-start
			for range 8 {
				entry, err := a.codeHostEntryFor(target.String())
				if err != nil || entry == nil || entry.Token != "synthetic-concurrent-canary" {
					t.Error("concurrent credential resolution failed")
					return
				}
				entries, err := a.codeHosts()
				if err != nil {
					t.Error(err)
					return
				}
				if _, _, ok := fetch.Parse(target, entries); !ok {
					t.Error("snapshot lost its host")
				}
				if _, _, ok := fetch.Parse(target, snapshot); !ok {
					t.Error("original snapshot lost its host")
				}
			}
		})
	}
	close(start)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("keyring lookups=%d, want 1", calls.Load())
	}
	if snapshot[0].Token != "{{keyring:fixture/account}}" {
		t.Error("published entries snapshot mutated")
	}
}

func TestReviewConcurrentContextCredentials(t *testing.T) {
	clearTokenEnv(t)
	var calls atomic.Int32
	previous := secret.Chain
	secret.Chain = func(_, _ string) (string, error) { calls.Add(1); return "synthetic-context-canary", nil }
	t.Cleanup(func() { secret.Chain = previous })
	srv, f := cliGitHubFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer synthetic-context-canary" {
			t.Error("context request lost credential")
		}
		if strings.Contains(r.URL.Path, "/git/matching-refs/") {
			fmt.Fprint(w, `[{"ref":"refs/heads/main","object":{"sha":"0123456789abcdef0123456789abcdef01234567","type":"commit"}}]`)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "ok\n")
	})
	a := newTestApp(Config{Cookies: "none", CodeHosts: []CodeHostEntry{{Kind: "github", URL: srv.URL, Token: "{{keyring:fixture/account}}"}}}, ProjectSettings{})
	urls := make([]string, 32)
	for i := range urls {
		urls[i] = srv.URL + "/acme/repo/blob/main/a.md"
	}
	for _, result := range a.fetchAll(context.Background(), f, urls, 8, 0) {
		if result.code != 0 {
			t.Fatalf("context fetch failed with code %d", result.code)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("context keyring lookups=%d, want 1", calls.Load())
	}
}

func TestReviewConcurrentContextCachesCredentialFailure(t *testing.T) {
	clearTokenEnv(t)
	var keyring, vault atomic.Int32
	previousChain, previousTransport := secret.Chain, http.DefaultTransport
	secret.Chain = func(_, _ string) (string, error) {
		keyring.Add(1)
		return "synthetic-vault-token", nil
	}
	http.DefaultTransport = trustTransport(func(r *http.Request) (*http.Response, error) {
		vault.Add(1)
		if r.URL.Host != "vault.invalid" {
			t.Error("credential failure allowed a page request")
		}
		return &http.Response{StatusCode: http.StatusForbidden, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	t.Cleanup(func() { secret.Chain, http.DefaultTransport = previousChain, previousTransport })
	a := newTestApp(Config{Cookies: "none", Vault: VaultConfig{Address: "https://vault.invalid", KV: 2},
		CodeHosts: []CodeHostEntry{{Kind: "gitlab", URL: "https://gitlab.example.com", Token: "{{vault:kv/test#token}}"}}}, ProjectSettings{})
	urls := make([]string, 32)
	for i := range urls {
		urls[i] = "https://gitlab.example.com/owner/repo"
	}
	for _, result := range a.fetchAll(context.Background(), &fetch.Fetcher{}, urls, 8, 0) {
		if result.code != int(errs.Upstream) || !strings.Contains(result.fail, "refused the token") {
			t.Fatal("context lost credential failure semantics")
		}
	}
	if keyring.Load() != 1 || vault.Load() != 1 {
		t.Fatalf("failed credential lookups: keyring=%d vault=%d, want 1/1", keyring.Load(), vault.Load())
	}
}

func TestReviewConfluenceInventory(t *testing.T) {
	for _, trusted := range []bool{false, true} {
		for _, source := range []string{"env", "keyring", "vault", "missing", "malformed"} {
			t.Run(fmt.Sprintf("trusted=%t/%s", trusted, source), func(t *testing.T) {
				configHome(t)
				clearTokenEnv(t)
				t.Setenv("JGET_REVIEW_INVENTORY_TOKEN", "synthetic-inventory-canary")
				t.Setenv("JGET_REVIEW_MISSING_TOKEN", "")
				keyring, vault := trustSources(t)
				value := map[string]string{"env": "{{env:JGET_REVIEW_INVENTORY_TOKEN}}", "keyring": "{{keyring:fixture/account}}", "vault": "{{vault:kv/test#token}}", "missing": "{{env:JGET_REVIEW_MISSING_TOKEN}}", "malformed": "{{unknown:malformed-canary}}"}[source]
				path := filepath.Join(t.TempDir(), "explicit.toml")
				body := trustConfig("instances", "https://wiki.example.com", value) + trustConfig("instances", "https://other.example.com", "")
				if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
				if !trusted {
					path = settingsFixture(t, ".", body, 0o600)
				}
				a, _ := warnApp(Config{StateDir: t.TempDir(), Vault: VaultConfig{Address: "https://vault.invalid", KV: 2}})
				creds, err := a.credentialInventory(libconfig.Location{Path: path, Trusted: trusted, Explicit: trusted})
				if source == "malformed" {
					if errs.CodeOf(err) != errs.Config || !strings.Contains(err.Error(), "confluence.instances[0].token: invalid") || strings.Contains(err.Error(), "malformed-canary") {
						t.Fatal("malformed instance reference did not fail safely")
					}
				} else {
					if err != nil || len(creds) != 2 {
						t.Fatal("selected document inventory omitted instance credentials")
					}
					for i, c := range creds {
						key := fmt.Sprintf("confluence.instances[%d].token", i)
						if c.ConfigKey != key || c.Name != key || c.Service != keyringService || c.Trusted != trusted {
							t.Fatal("instance identity or trust mismatch")
						}
					}
					if creds[0].Account != "wiki.example.com" || creds[1].Account != "other.example.com" || creds[0].Ref != value || creds[1].Ref != "" {
						t.Fatal("instance reference or account mismatch")
					}
					status := secret.Status(creds[0], nil, nil, a.refOptions(trusted).Check)
					want := secret.StateSelected
					if !trusted {
						want = secret.StateNotApplicable
					} else if source == "missing" {
						want = secret.StateUnavailable
					}
					if len(status.Sources) != 1 || status.Sources[0].State != want {
						t.Fatal("instance status mismatch")
					}
					repeat, err := a.credentialInventory(libconfig.Location{Path: path, Trusted: trusted})
					if err != nil || repeat[0].ConfigKey != creds[0].ConfigKey || repeat[0].Account != creds[0].Account {
						t.Fatal("inventory identity is unstable")
					}
				}
				wantKeyring := 0
				if trusted && source == "keyring" {
					wantKeyring = 1
				}
				if *keyring != wantKeyring || *vault != 0 {
					t.Fatalf("lookups: keyring=%d vault=%d", *keyring, *vault)
				}
			})
		}
	}
}
