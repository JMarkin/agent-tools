package cli

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

type trustTransport func(*http.Request) (*http.Response, error)

func (f trustTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func trustSources(t *testing.T) (keyring, vault *int) {
	t.Helper()
	keyring, vault = new(int), new(int)
	oldChain, oldTransport := secret.Chain, http.DefaultTransport
	secret.Chain = func(_, _ string) (string, error) {
		*keyring++
		return "synthetic-trust-value", nil
	}
	http.DefaultTransport = trustTransport(func(r *http.Request) (*http.Response, error) {
		*vault++
		if r.URL.Host != "vault.invalid" {
			return nil, fmt.Errorf("unexpected test request")
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"data":{"data":{"token":"synthetic-trust-value"}}}`))}, nil
	})
	t.Cleanup(func() { secret.Chain, http.DefaultTransport = oldChain, oldTransport })
	return keyring, vault
}

func trustConfig(section, origin, reference string) string {
	switch section {
	case "github":
		return "[github]\nhost = \"ghe.example.com\"\ntoken = \"" + reference + "\"\n"
	case "code_hosts":
		return "[[code_hosts]]\nkind = \"gitlab\"\nurl = \"https://gitlab.example.com\"\ntoken = \"" + reference + "\"\n"
	default:
		return "[[confluence.instances]]\nurl = \"" + origin + "\"\ntoken = \"" + reference + "\"\n"
	}
}

func TestDiscoveredSettingsReferencesStayUntrusted(t *testing.T) {
	for _, section := range []string{"github", "code_hosts", "instances"} {
		for _, source := range []string{"keyring:fixture/account", "vault:kv/test#token"} {
			for _, mode := range []os.FileMode{0o400, 0o600, 0o644} {
				t.Run(fmt.Sprintf("%s/%s/%04o", section, source, mode), func(t *testing.T) {
					configHome(t)
					clearGitHubEnv(t)
					t.Setenv("JGET_GITLAB_TOKEN", "")
					t.Setenv("GITLAB_TOKEN", "")
					keyring, vault := trustSources(t)
					srv, _ := fixture(t, pageHTML, "text/html")
					path := settingsFixture(t, ".", trustConfig(section, srv.URL, "{{"+source+"}}"), mode)
					var out, stderr bytes.Buffer
					a := newApp(&out, &stderr, strings.NewReader(""))
					// A backend from a trusted source must not elevate the referring file.
					a.cfg.Vault = VaultConfig{Address: "https://vault.invalid", KV: 2}
					root := newRoot(a)
					args := []string{"version"}
					if section == "instances" {
						args = []string{"fetch", srv.URL + "/pages/1/Test"}
					}
					root.SetArgs(args)
					err := root.Execute()
					if err == nil && section != "instances" {
						_, err = a.codeHostEntryFor(trustHostURL(section))
					}
					if mode == 0o644 {
						if !strings.Contains(stderr.String(), "chmod 600") {
							t.Errorf("missing mode refusal: %s", stderr.String())
						}
					} else if errs.CodeOf(err) != errs.Config || err == nil || !strings.Contains(err.Error(), "config found in the working directory gets no") {
						t.Errorf("error = %v, want Config and the discovered-config refusal", err)
					}
					if section != "instances" {
						args = []string{"fetch", trustHostURL(section), "--offline"}
					}
					code, _, diagnostic := jget(t, args...)
					if mode != 0o644 && (code != int(errs.Config) || !strings.Contains(diagnostic, "config found in the working directory gets no")) {
						t.Errorf("code = %d, stderr = %q, want discovered-config refusal", code, diagnostic)
					}
					if *keyring != 0 || *vault != 0 {
						t.Errorf("keyring = %d, vault = %d, want zero", *keyring, *vault)
					}
					if strings.Contains(out.String()+stderr.String(), "synthetic-trust-value") {
						t.Error("resolved value reached output")
					}
					if a.project.Path != "" && !strings.Contains(a.project.Path, filepath.Base(path)) {
						t.Error("lost project path")
					}
				})
			}
		}
	}
}

func TestProjectVaultDeclarationIsRefused(t *testing.T) {
	for _, table := range []string{"[vault]\naddress = \"https://vault.invalid\"\n", "[vault.backends.dev]\naddress = \"https://vault.invalid\"\n", "[vault]\n"} {
		t.Run(table, func(t *testing.T) {
			configHome(t)
			clearGitHubEnv(t)
			keyring, vault := trustSources(t)
			settingsFixture(t, ".", table, 0o600)
			code, _, stderr := jget(t, "version")
			if code != 0 || !strings.Contains(stderr, "project config cannot declare vault backends") {
				t.Errorf("code = %d, stderr = %q", code, stderr)
			}
			if *keyring != 0 || *vault != 0 {
				t.Errorf("keyring = %d, vault = %d", *keyring, *vault)
			}
		})
	}
}

func TestTrustedSettingsReferences(t *testing.T) {
	for _, location := range []string{"flag", "environment", "user"} {
		for _, section := range []string{"github", "code_hosts", "instances"} {
			for _, source := range []string{"keyring:fixture/account", "vault:kv/test#token"} {
				t.Run(location+"/"+section+"/"+source, func(t *testing.T) {
					configHome(t)
					clearGitHubEnv(t)
					t.Setenv("JGET_GITLAB_TOKEN", "")
					t.Setenv("GITLAB_TOKEN", "")
					keyring, vault := trustSources(t)
					srv, seen := fixture(t, pageHTML, "text/html")
					body := trustConfig(section, srv.URL, "{{"+source+"}}") + "[vault]\naddress = \"https://vault.invalid\"\nkv = 2\n"
					path := settingsPath(t)
					if location != "user" {
						path = filepath.Join(t.TempDir(), "explicit.toml")
					}
					if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
						t.Fatal(err)
					}
					args := []string{"version"}
					if section == "instances" {
						args = []string{"fetch", srv.URL + "/pages/1/Test"}
					}
					if location == "flag" {
						args = append(args, "--config", path)
					}
					if location == "environment" {
						t.Setenv(Tool.Env, path)
					}
					var out, stderr bytes.Buffer
					a := newApp(&out, &stderr, strings.NewReader(""))
					root := newRoot(a)
					root.SetArgs(args)
					if err := root.Execute(); err != nil {
						t.Fatal(err)
					}
					if section != "instances" {
						entry, err := a.codeHostEntryFor(trustHostURL(section))
						if err != nil || entry == nil || entry.Token != "synthetic-trust-value" {
							t.Fatalf("credential resolution: entry = %v, error = %v", entry, err)
						}
					}
					wantVault := 0
					if strings.HasPrefix(source, "vault:") {
						wantVault = 1
					}
					if *keyring != 1 || *vault != wantVault {
						t.Errorf("keyring = %d, vault = %d, want 1/%d", *keyring, *vault, wantVault)
					}
					if section == "instances" && seen.Get("Authorization") != "Bearer synthetic-trust-value" {
						t.Error("resolved credential did not reach request")
					}
				})
			}
		}
	}
}

func TestCodeHostReferenceTrustFollowsTokenSource(t *testing.T) {
	for _, section := range []string{"github", "code_hosts"} {
		t.Run(section, func(t *testing.T) {
			configHome(t)
			clearGitHubEnv(t)
			t.Setenv("JGET_GITLAB_TOKEN", "")
			t.Setenv("GITLAB_TOKEN", "")
			keyring, vault := trustSources(t)
			settingsFixture(t, ".", trustConfig(section, "", ""), 0o600)
			var out, stderr bytes.Buffer
			a := newApp(&out, &stderr, strings.NewReader(""))
			if section == "github" {
				a.cfg.GitHub = GitHubConfig{Host: "ghe.example.com", Token: "{{keyring:fixture/account}}"}
			} else {
				a.cfg.CodeHosts = []CodeHostEntry{{Kind: "gitlab", URL: "https://gitlab.example.com", Token: "{{keyring:fixture/account}}"}}
			}
			root := newRoot(a)
			root.SetArgs([]string{"version"})
			if err := root.Execute(); err != nil {
				t.Fatalf("trusted token behind project declaration: %v", err)
			}
			if _, err := a.codeHostEntryFor(trustHostURL(section)); err != nil {
				t.Fatal(err)
			}
			if *keyring != 1 || *vault != 0 {
				t.Errorf("keyring = %d, vault = %d, want 1/0", *keyring, *vault)
			}
		})
	}
}

func trustHostURL(section string) string {
	if section == "github" {
		return "https://ghe.example.com/owner/repo"
	}
	return "https://gitlab.example.com/owner/repo"
}

func TestCredentialResolutionIsDemandDriven(t *testing.T) {
	configHome(t)
	clearGitHubEnv(t)
	t.Setenv("JGET_GITLAB_TOKEN", "")
	t.Setenv("GITLAB_TOKEN", "")
	keyring, vault := trustSources(t)
	path := filepath.Join(t.TempDir(), "explicit.toml")
	body := `[[code_hosts]]
kind = "github"
url = "https://ghe.example.com"
token = "{{vault:kv/test#token}}"
[[code_hosts]]
kind = "gitlab"
url = "https://gitlab.example.com"
token = "{{vault.broken:kv/test#token}}"
[vault]
address = "https://vault.invalid"
kv = 2
[vault.backends.broken]
address = "https://broken.invalid"
kv = 2
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, _ := fixture(t, pageHTML, "text/html")
	for _, args := range [][]string{{"config", "path"}, {"config", "show"}, {"auth", "status"}, {"version"}, {"fetch", srv.URL}} {
		t.Run(strings.Join(args, "/"), func(t *testing.T) {
			code, _, diagnostic := jget(t, append(args, "--config", path)...)
			if code != 0 || *keyring != 0 || *vault != 0 {
				t.Fatalf("code = %d, keyring = %d, vault = %d, stderr = %s", code, *keyring, *vault, diagnostic)
			}
		})
	}
	var out, diagnostic bytes.Buffer
	a := newApp(&out, &diagnostic, nil)
	root := newRoot(a)
	root.SetArgs([]string{"version", "--config", path})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.guard(); err != nil {
		t.Fatal(err)
	}
	if entry, err := a.codeHostEntryFor("https://unrelated.example.com/page"); err != nil || entry != nil {
		t.Fatalf("unrelated entry = %v, error = %v", entry, err)
	}
	if *vault != 0 || *keyring != 0 {
		t.Fatal("guard or unrelated host resolved a credential")
	}
	for range 2 {
		entry, err := a.codeHostEntryFor(trustHostURL("github"))
		if err != nil || entry == nil || entry.Token != "synthetic-trust-value" {
			t.Fatalf("selected credential: entry = %v, error = %v", entry, err)
		}
	}
	if *vault != 1 || *keyring != 1 {
		t.Fatalf("selected: vault = %d, keyring = %d", *vault, *keyring)
	}
	_, err := a.codeHostEntryFor(trustHostURL("code_hosts"))
	if err == nil || errs.CodeOf(err) != errs.Upstream {
		t.Fatalf("requested broken backend: %v", err)
	}
}
