package ref

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

func TestExpandEscapedLiteralThroughPublicAPIs(t *testing.T) {
	calls := 0
	o := Options{Trusted: true, Keyring: func(_, _ string) (string, error) { calls++; return "", nil },
		Token: func() (string, error) { calls++; return "", nil }}
	input, want := "{{{vault:kv/work#token}}", "{{vault:kv/work#token}}"
	if got, err := Expand("token", input, o); err != nil || got != want {
		t.Errorf("Expand = %q, %v; want escaped literal", got, err)
	}
	if source, got, err := o.ExpandResolved("token", input); err != nil || got != want || source != "" {
		t.Errorf("ExpandResolved = %q, %q, %v; want literal with no source", source, got, err)
	}
	if calls != 0 {
		t.Errorf("source calls = %d, want zero", calls)
	}
}

func TestMalformedCredentialErrorsDoNotEchoValues(t *testing.T) {
	for _, value := range []string{"private-value{{tail", "{{nope:private-value}}", "{{vault:private-value}}"} {
		calls := 0
		o := Options{Trusted: true, Keyring: func(_, _ string) (string, error) { calls++; return "", nil },
			Token: func() (string, error) { calls++; return "", nil }}
		_, err := Expand("work.token", value, o)
		if err == nil || !strings.Contains(err.Error(), "work.token") || strings.Contains(err.Error(), "private-value") || calls != 0 {
			t.Errorf("Expand error = %v, source calls = %d; want safe keyed error before I/O", err, calls)
		}
		if _, err := SourceOf(value); err == nil || strings.Contains(err.Error(), "private-value") {
			t.Errorf("SourceOf error = %v; want safe error", err)
		}
	}
}

func TestReadVaultKeepsConfigTokenAfterKeyringFailure(t *testing.T) {
	for _, lookupErr := range []error{secret.ErrLocked, errors.New("keyring unavailable")} {
		t.Setenv("VAULT_TOKEN", "")
		requests := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests++
			if r.Header.Get("X-Vault-Token") != "fixture-config-token" {
				t.Error("configured fallback token did not authenticate the request")
			}
			_, _ = w.Write([]byte(`{"data":{"data":{"token":"fixture-answer"}}}`))
		}))
		o := vaultOptions(server.URL, 0)
		o.Token = func() (string, error) {
			return secret.Resolve("VAULT_TOKEN", "vault", "token", "fixture-config-token",
				func(_, _ string) (string, error) { return "", lookupErr })
		}
		got, err := Expand("token", "{{vault:kv/work#token}}", o)
		server.Close()
		if err != nil || got != "fixture-answer" || requests != 1 {
			t.Errorf("Expand = %q, %v, requests = %d; want config fallback", got, err, requests)
		}
	}
}
