package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

const statusHost = "[[code_hosts]]\nkind='gitlab'\nname='work'\nurl='https://gitlab.example.com'\n"

type codeHostStatusCase struct {
	name, doc, variable, value, wantName, wantState string
	trusted, wantError                              bool
}

func codeHostStatusCases() []codeHostStatusCase {
	return []codeHostStatusCase{
		{"named malformed", statusHost + "token='{{nope:shadowed}}'", "JGET_WORK_TOKEN", " named-answer ", "JGET_WORK_TOKEN", secret.StateSelected, true, false},
		{"kind vault", statusHost + "token='{{vault:kv/item#token}}'", "JGET_GITLAB_TOKEN", "kind-answer", "JGET_GITLAB_TOKEN", secret.StateSelected, true, false},
		{"vendor public", "[[code_hosts]]\nkind='gitlab'\nurl='https://gitlab.com'\ntoken='{{nope:x}}'", "GITLAB_TOKEN", "vendor-answer", "GITLAB_TOKEN", secret.StateSelected, true, false},
		{"vendor private", statusHost, "GITLAB_TOKEN", "vendor-answer", "code_hosts[0].token", secret.StateUnavailable, true, false},
		{"ambiguous kind", statusHost + "[[code_hosts]]\nkind='gitlab'\nurl='https://other.example.com'", "JGET_GITLAB_TOKEN", "ambiguous-answer", "code_hosts[0].token", secret.StateUnavailable, true, false},
		{"untrusted", statusHost + "token='{{env:CODEHOST_REF_TOKEN}}'", "JGET_WORK_TOKEN", "ordinary-answer", "{{env:CODEHOST_REF_TOKEN}}", secret.StateNotApplicable, false, false},
		{"reference", statusHost + "token='{{env:CODEHOST_REF_TOKEN}}'", "CODEHOST_REF_TOKEN", "reference-answer", "{{env:CODEHOST_REF_TOKEN}}", secret.StateSelected, true, false},
		{"literal", statusHost + "token='literal-answer'", "", "", "code_hosts[0].token", secret.StateSelected, true, false},
		{"selected malformed", statusHost + "token='{{nope:active}}'", "", "", "", "", true, true},
		{"legacy", "[github]\ntoken='{{nope:shadowed}}'", "GITHUB_TOKEN", "legacy-answer", "GITHUB_TOKEN", secret.StateSelected, true, false},
		{"implicit github ambiguity", "[[code_hosts]]\nkind='github'\nurl='https://private.example.com'", "JGET_GITHUB_TOKEN", "kind-answer", "code_hosts[0].token", secret.StateUnavailable, true, false},
		{"implicit github active malformed", "[[code_hosts]]\nkind='github'\nurl='https://private.example.com'\ntoken='{{nope:active}}'", "JGET_GITHUB_TOKEN", "kind-answer", "", "", true, true},
	}
}

func codeHostStatusApp(t *testing.T, doc string, trusted bool) (*app, libconfig.Location) {
	t.Helper()
	configHome(t)
	clearTokenEnv(t)
	for _, key := range []string{"JGET_WORK_TOKEN", "JGET_PEER_TOKEN", "CODEHOST_REF_TOKEN", "JGET_GITLAB_HOST"} {
		t.Setenv(key, "")
	}
	path := filepath.Join(t.TempDir(), "settings.toml")
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatal("fixture write failed")
	}
	a := newApp(&bytes.Buffer{}, &bytes.Buffer{}, nil)
	a.cfg.StateDir = t.TempDir()
	return a, libconfig.Location{Path: path, Trusted: trusted}
}

func TestCodeHostStatus(t *testing.T) {
	for _, tc := range codeHostStatusCases() {
		t.Run(tc.name, func(t *testing.T) {
			a, loc := codeHostStatusApp(t, tc.doc, tc.trusted)
			if tc.variable != "" {
				t.Setenv(tc.variable, tc.value)
			}
			credentials, err := a.credentialInventory(loc)
			if tc.wantError {
				if err == nil || !strings.Contains(err.Error(), "invalid credential reference") {
					t.Error("selected malformed reference did not fail")
				}
				return
			}
			if err != nil {
				t.Fatal("inventory failed")
			}
			if len(credentials) == 0 {
				t.Fatal("missing document credential")
			}
			c := credentials[0]
			lookup := func(_, _ string) (string, error) { t.Error("automatic keyring lookup"); return "", nil }
			options := ref.Options{Trusted: c.Trusted}
			result := secret.Status(c, lookup, lookup, options.Check)
			if len(result.Sources) != 1 {
				t.Fatalf("source count = %d, want 1", len(result.Sources))
			}
			source := result.Sources[0]
			if source.Name != tc.wantName || source.State != tc.wantState {
				t.Error("status disagrees with source selection")
			}
			if result.Credential.ConfigValue != "" {
				t.Error("credential value retained in status")
			}
		})
	}
}

func TestCodeHostStatusInvocationPeers(t *testing.T) {
	a, loc := codeHostStatusApp(t, statusHost, true)
	t.Setenv("JGET_PEER_TOKEN", " peer-answer ")
	a.cfgPath = loc.Path
	a.cfg.CodeHosts = []CodeHostEntry{
		{Kind: "gitlab", Name: "peer", URL: "https://gitlab.example.com", Token: "{{nope:shadowed}}"},
		{Kind: "gitlab", URL: "https://other.example.com"},
	}
	a.project.CodeHosts = []CodeHostEntry{{Kind: "gitlab", Name: "work", URL: "https://gitlab.example.com"}}
	a.project.Trusted = true
	credentials, err := a.credentialInventory(loc)
	if err != nil || len(credentials) != 1 {
		t.Fatal("inventory did not preserve selected document rows")
	}
	result := secret.Status(credentials[0], nil, nil, nil)
	if len(result.Sources) != 1 || result.Sources[0].Name != "JGET_PEER_TOKEN" || result.Selected != secret.SourceEnv {
		t.Fatal("wrong duplicate-peer status")
	}
	entries, err := a.resolveCodeHosts()
	if err != nil || entries[0].Token != "peer-answer" || entries[0].Source != "env:JGET_PEER_TOKEN" {
		t.Fatal("runtime disagrees with peer status")
	}
}
