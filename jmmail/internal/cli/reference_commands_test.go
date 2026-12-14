package cli

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

type referenceTransport func(*http.Request) (*http.Response, error)

func (f referenceTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func referenceNoSources(t *testing.T) {
	t.Helper()
	calls := 0
	previousLookup := keychainLookup
	keychainLookup = func(_, _ string) (string, error) { calls++; return "", errors.New("unexpected keyring lookup") }
	t.Cleanup(func() { keychainLookup = previousLookup })
	previousChain, previousTransport := secret.Chain, http.DefaultTransport
	secret.Chain = func(_, _ string) (string, error) {
		calls++
		return "", errors.New("unexpected credential lookup")
	}
	http.DefaultTransport = referenceTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, errors.New("unexpected HTTP request")
	})
	bin, marker := t.TempDir(), filepath.Join(t.TempDir(), "lookups")
	t.Setenv("REFERENCE_LOOKUP_MARKER", marker)
	for _, name := range []string{"rbw", "security"} {
		script := "#!/bin/sh\necho called >> \"$REFERENCE_LOOKUP_MARKER\"\nexit 1\n"
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Cleanup(func() {
		secret.Chain, http.DefaultTransport = previousChain, previousTransport
		if calls != 0 {
			t.Errorf("credential/HTTP calls = %d, want zero", calls)
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Errorf("keyring binary ran: %v", err)
		}
	})
}

const referenceConfig = "default_account = \"work\"\n[accounts.work]\nprotocol = \"imap\"\nemail = \"reader@example.invalid\"\npassword = \"%s\"\n[accounts.work.imap]\nhost = \"imap.invalid\"\n"

func TestReferenceCommandsLiteralNoSources(t *testing.T) {
	path := referenceMailPath(t)
	t.Setenv("JMMMAIL_WORK_PASSWORD", "")
	referenceNoSources(t)
	body := fmt.Sprintf(referenceConfig, "synthetic-literal")
	referenceWriteFile(t, path, body)
	for _, args := range [][]string{{"config", "show"}, {"config", "path"}} {
		code, out, diagnostic := mail(t, args...)
		if code != 0 || diagnostic != "" {
			t.Fatalf("%v: code = %d, stderr = %q", args, code, diagnostic)
		}
		if args[1] == "path" && out != path+"\n" {
			t.Errorf("path = %q, want %q", out, path+"\n")
		}
		if args[1] == "show" && !strings.Contains(out, "accounts.work.password = <masked> # file"+"\n") {
			t.Errorf("missing masked literal: %s", out)
		}
		if strings.Contains(out+diagnostic, "synthetic-literal") {
			t.Fatal("literal credential leaked")
		}
	}
}

func TestReferenceCommandsReportMasking(t *testing.T) {
	for i, value := range []string{"{{env:REFERENCE_CREDENTIAL}}", "{{keyring:fixture/account}}", "{{vault:kv/work#password}}", "synthetic-secret{{tail", "{{{env:REFERENCE_CREDENTIAL}}"} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			path := referenceMailPath(t)
			t.Setenv("JMMMAIL_WORK_PASSWORD", "")
			t.Setenv("REFERENCE_CREDENTIAL", "synthetic-resolved")
			referenceNoSources(t)
			body := "x_note = '{{env:REFERENCE_NOTE}}'\n" + fmt.Sprintf(referenceConfig, value)
			referenceWriteFile(t, path, body)
			args := []string{"config", "show"}
			code, out, diagnostic := mail(t, args...)
			if code != 0 || diagnostic != "" {
				t.Fatalf("code = %d, stderr = %q", code, diagnostic)
			}
			for _, want := range []string{`x_note = "{{env:REFERENCE_NOTE}}" # file`, "accounts.work.password = <masked> # file"} {
				if !strings.Contains(out, want+"\n") {
					t.Errorf("missing %q in %s", want, out)
				}
			}
			for _, leak := range []string{value, "synthetic-resolved"} {
				if strings.Contains(out+diagnostic, leak) {
					t.Errorf("credential leaked: %q", leak)
				}
			}
		})
	}
}

func TestReferenceCommandsUnusedVaultNoRequests(t *testing.T) {
	path := referenceMailPath(t)
	t.Setenv("JMMMAIL_WORK_PASSWORD", "")
	t.Setenv("VAULT_TOKEN", "synthetic-vault-token")
	referenceNoSources(t)
	body := fmt.Sprintf(referenceConfig, "{{vault:kv/work#password}}") + "[vault]\naddress = 'http://127.0.0.1:1'\n[vault.backends.unused]\naddress = 'http://127.0.0.1:2'\n"
	referenceWriteFile(t, path, body)
	for _, args := range [][]string{{"config", "path"}, {"config", "show"}} {
		code, out, diagnostic := mail(t, args...)
		if code != 0 || diagnostic != "" || out == "" {
			t.Fatalf("%v: code = %d, stdout = %q, stderr = %q", args, code, out, diagnostic)
		}
		if strings.Contains(out+diagnostic, "synthetic-vault-token") {
			t.Fatal("Vault token leaked")
		}
	}
}

func TestReferenceCommandsUntrustedRefusal(t *testing.T) {
	for _, source := range []string{"keyring:fixture/account", "vault:kv/work#password"} {
		t.Run(source, func(t *testing.T) {
			_ = referenceMailPath(t)
			t.Setenv("JMMMAIL_WORK_PASSWORD", "")
			referenceNoSources(t)
			path := ".jmmail/config.toml"
			body := fmt.Sprintf(referenceConfig, "{{"+source+"}}")
			referenceWriteFile(t, path, body)
			args := []string{"sync"}
			code, out, diagnostic := mail(t, args...)
			if code != 3 || !strings.Contains(diagnostic, "config found in the working directory gets no") {
				t.Fatalf("code = %d, stdout = %q, stderr = %q", code, out, diagnostic)
			}
		})
	}
}

func TestReferenceCommandsStatusStates(t *testing.T) {
	for _, tc := range []struct {
		name, value, state string
		trusted            bool
		code               int
	}{
		{"available", "synthetic-env-answer", "selected", true, 0},
		{"missing", "", "unavailable", true, 3},
		{"untrusted", "synthetic-env-answer", "not applicable (untrusted config)", false, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := referenceMailPath(t)
			t.Setenv("JMMMAIL_WORK_PASSWORD", "")
			referenceNoSources(t)
			t.Setenv("REFERENCE_STATUS_VALUE", tc.value)
			if !tc.trusted {
				path = ".jmmail/config.toml"
			}
			body := fmt.Sprintf(referenceConfig, "{{env:REFERENCE_STATUS_VALUE}}")
			referenceWriteFile(t, path, body)
			args := []string{"auth", "status"}
			code, out, diagnostic := mail(t, args...)
			if code != tc.code || !strings.Contains(out, "  env: {{env:REFERENCE_STATUS_VALUE}} - "+tc.state+"\n") {
				t.Fatalf("code = %d, stdout = %q, stderr = %q; want %d/%s", code, out, diagnostic, tc.code, tc.state)
			}
			if strings.Contains(out+diagnostic, "synthetic-env-answer") {
				t.Fatal("status leaked credential")
			}
		})
	}
}

func referenceWriteFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func referenceMailPath(t *testing.T) string {
	t.Helper()
	configHome(t)
	return mailConfig(t)
}
