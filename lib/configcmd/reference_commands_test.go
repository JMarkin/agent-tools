package configcmd

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

type referenceReportTransport func(*http.Request) (*http.Response, error)

func (f referenceReportTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func referenceReportNoSources(t *testing.T) {
	t.Helper()
	calls := 0
	lookup := func(_, _ string) (string, error) { calls++; return "", errors.New("unexpected keyring lookup") }
	stubKeyring(t, lookup, lookup)
	previous := http.DefaultTransport
	http.DefaultTransport = referenceReportTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, errors.New("unexpected HTTP request")
	})
	t.Cleanup(func() {
		http.DefaultTransport = previous
		if calls != 0 {
			t.Errorf("source calls = %d, want zero", calls)
		}
	})
}

func TestReferenceCommandsLiteralRenderNoSources(t *testing.T) {
	referenceReportNoSources(t)
	a := newAdapter(t, func(config.Location) ([]Entry, error) {
		return []Entry{
			{Key: "endpoint", Value: "https://example.invalid", Origin: "file"},
			{Key: "token", Value: "synthetic-literal", Origin: "file"},
		}, nil
	})
	a.Credentials = func(config.Location) ([]secret.Credential, error) {
		t.Error("inspection requested credentials")
		return nil, nil
	}
	path := userPath(t, a)
	writeFile(t, path, "endpoint = 'https://example.invalid'\ntoken = 'synthetic-literal'\n")
	for _, args := range [][]string{{"config", "show"}, {"config", "path"}} {
		out, diagnostic, err := runTool(t, a, args...)
		if err != nil || diagnostic != "" {
			t.Fatalf("%v: err = %v, stderr = %q", args, err, diagnostic)
		}
		want := path + "\n"
		if args[1] == "show" {
			want = "path = " + path + "\nendpoint = \"https://example.invalid\" # file\ntoken = <masked> # file\n"
		}
		if out != want {
			t.Errorf("stdout = %q, want %q", out, want)
		}
	}
}

func TestReferenceCommandsReportsAllVaultBackendsWithoutIO(t *testing.T) {
	referenceReportNoSources(t)
	t.Setenv("VAULT_TOKEN", "synthetic-env-token")
	refs := []string{"{{vault:kv/work#password}}", "{{vault.alpha:kv/work#password}}", "{{vault.beta:kv/work#password}}"}
	creds := make([]secret.Credential, 0, len(refs))
	for _, text := range refs {
		creds = append(creds, secret.Credential{Name: text, ConfigKey: "work.password", Ref: text, Trusted: true, Required: true})
	}
	a := credentialsAdapter(t, creds...)
	writeFile(t, userPath(t, a), "[vault]\naddress = 'http://127.0.0.1:1'\ntoken = 'synthetic-config-token'\n[vault.backends.alpha]\naddress = 'http://127.0.0.1:2'\n[vault.backends.beta]\naddress = 'http://127.0.0.1:3'\n")
	out, diagnostic, err := runTool(t, a, "auth", "status")
	if err != nil || diagnostic != "" {
		t.Fatalf("err = %v, stderr = %q", err, diagnostic)
	}
	var want strings.Builder
	for _, text := range refs {
		want.WriteString("credential: " + text + " (required)\n  vault: " + text + " - selected\n")
	}
	if out != want.String() {
		t.Errorf("stdout = %q, want %q", out, want.String())
	}
	if strings.Contains(out+diagnostic, "synthetic-") {
		t.Fatal("report leaked token")
	}
}
