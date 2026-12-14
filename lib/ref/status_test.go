package ref

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

func TestCheckReferenceAvailability(t *testing.T) {
	t.Setenv("REF_STATUS_PRESENT", "hidden-value")
	t.Setenv("REF_STATUS_EMPTY", "")
	t.Setenv("REF_STATUS_MISSING", "")
	if err := os.Unsetenv("REF_STATUS_MISSING"); err != nil {
		t.Fatal(err)
	}
	previous := send
	send = func(*http.Client, *http.Request) (*http.Response, error) {
		t.Fatal("status made an HTTP request")
		return nil, nil
	}
	t.Cleanup(func() { send = previous })
	for _, tc := range []struct {
		value, source     string
		available, locked bool
	}{
		{"{{env:REF_STATUS_PRESENT}}", SourceEnv, true, false},
		{"{{env:REF_STATUS_EMPTY}}", SourceEnv, false, false},
		{"{{env:REF_STATUS_MISSING}}", SourceEnv, false, false},
		{"{{keyring:tool/work}}", SourceKeyring, true, false},
		{"{{keyring:tool/locked}}", SourceKeyring, false, true},
		{"{{keyring:tool/missing}}", SourceKeyring, false, false},
		{"{{vault:kv/work#token}}", SourceVault, true, false},
		{"{{vault.work:kv/work#token}}", SourceVault, true, false},
		{"{{vault.unknown:kv/work#token}}", SourceVault, false, false},
		{"{{vault.empty:kv/work#token}}", SourceVault, false, false},
	} {
		t.Run(tc.value, func(t *testing.T) {
			calls := 0
			o := Options{Trusted: true, Vaults: map[string]Backend{"": {Address: "http://127.0.0.1:1"}, "work": {Address: "not validated here"}, "empty": {}}, Token: func() (string, error) { t.Fatal("status resolved a token"); return "", nil }, Keyring: func(_, account string) (string, error) {
				calls++
				switch account {
				case "locked":
					return "", fmt.Errorf("wrapped: %w", secret.ErrLocked)
				case "missing":
					return "", nil
				}
				return "hidden-value", nil
			}}
			source, err := o.Check(tc.value)
			if source != tc.source || (err == nil) != tc.available || errors.Is(err, secret.ErrLocked) != tc.locked {
				t.Fatalf("source=%q, err=%v", source, err)
			}
			if err != nil && strings.Contains(err.Error(), "hidden-value") {
				t.Fatal("error leaked value")
			}
			if tc.source != SourceKeyring && calls != 0 {
				t.Fatal("unrelated keyring lookup")
			}
			calls = 0
			o.Trusted = false
			source, err = o.Check(tc.value)
			if source != tc.source || errs.CodeOf(err) != errs.Config || calls != 0 {
				t.Fatalf("untrusted: source=%q, err=%v, calls=%d", source, err, calls)
			}
		})
	}
}

func TestValidateUsesGrammarWithoutEchoingValues(t *testing.T) {
	for _, value := range []string{"{{nope:private-value}}", "private-value{{tail", "{{keyring:private-value}}", "{{vault:private-value}}"} {
		err := Validate("accounts.work.password", value)
		if errs.CodeOf(err) != errs.Config || !strings.Contains(err.Error(), "accounts.work.password") || strings.Contains(err.Error(), "private-value") {
			t.Fatalf("err=%v", err)
		}
	}
	for _, value := range []string{"literal", "{{{vault:literal}}", "{{env:ENV}}", "{{keyring:tool/work}}", "{{vault.work:kv/path#field}}"} {
		if err := Validate("credential", value); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCheckRejectsNonReferences(t *testing.T) {
	for _, value := range []string{"literal", "{{{env:ENV}}", "{{nope:private-value}}"} {
		source, err := (Options{Trusted: true}).Check(value)
		if source != "" || errs.CodeOf(err) != errs.Config || strings.Contains(err.Error(), "private-value") {
			t.Fatalf("source=%q, err=%v", source, err)
		}
	}
}
