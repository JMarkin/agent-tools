package ref

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

func TestNamedBackendsSelectDistinctAnswers(t *testing.T) {
	previous := send
	t.Cleanup(func() { send = previous })
	for _, tc := range []struct {
		name, reference, host, path, body, answer string
	}{
		{"default", "{{vault:kv/work#password}}", "default.invalid", "/v1/kv/data/work", `{"data":{"data":{"password":"synthetic-default"}}}`, "synthetic-default"},
		{"alpha", "{{vault.alpha:kv/work#password}}", "alpha.invalid", "/v1/kv/work", `{"data":{"password":"synthetic-alpha"}}`, "synthetic-alpha"},
		{"beta", "{{vault.beta:kv/work#password}}", "beta.invalid", "/v1/kv/data/work", `{"data":{"data":{"password":"synthetic-beta"}}}`, "synthetic-beta"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests, tokens := 0, 0
			send = func(_ *http.Client, r *http.Request) (*http.Response, error) {
				requests++
				if r.Method != http.MethodGet || r.URL.Host != tc.host || r.URL.Path != tc.path || r.Header.Get("X-Vault-Token") != "synthetic-vault-token" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			}
			backends := map[string]Backend{
				DefaultBackend: {Name: "default", Address: "https://default.invalid"},
				"alpha":        {Name: "alpha", Address: "https://alpha.invalid", Version: 1},
				"beta":         {Name: "beta", Address: "https://beta.invalid", Version: 2},
			}
			value, err := Expand("work.password", tc.reference, Options{
				Trusted: true, Vaults: backends,
				Token:   func() (string, error) { tokens++; return "synthetic-vault-token", nil },
				Keyring: func(_, _ string) (string, error) { t.Error("unexpected keyring lookup"); return "", nil },
			})
			if err != nil || value != tc.answer || requests != 1 || tokens != 1 {
				t.Fatalf("value = %q, err = %v, requests = %d, tokens = %d", value, err, requests, tokens)
			}
		})
	}
}

func TestNamedBackendUnknownFailsBeforeSourceIO(t *testing.T) {
	previous := send
	t.Cleanup(func() { send = previous })
	calls := 0
	send = func(_ *http.Client, _ *http.Request) (*http.Response, error) { calls++; return nil, nil }
	options := Options{
		Trusted: true,
		Vaults:  map[string]Backend{DefaultBackend: {Address: "https://default.invalid"}, "alpha": {Address: "https://alpha.invalid"}},
		Token:   func() (string, error) { calls++; return "synthetic-token", nil },
		Keyring: func(_, _ string) (string, error) { calls++; return "synthetic-keyring", nil },
	}
	value, err := Expand("work.password", "{{vault.unknown:kv/work#password}}", options)
	if errs.CodeOf(err) != errs.Config || value != "" || calls != 0 {
		t.Fatalf("value = %q, err = %v, source calls = %d", value, err, calls)
	}
}

func TestLiteralWithUnreachableBackendsMakesNoSourceIO(t *testing.T) {
	previous := send
	t.Cleanup(func() { send = previous })
	calls := 0
	send = func(_ *http.Client, _ *http.Request) (*http.Response, error) { calls++; return nil, nil }
	value, err := Expand("work.url", "literal-value", Options{
		Trusted: true, Vaults: map[string]Backend{DefaultBackend: {Address: "http://127.0.0.1:1"}},
		Token:   func() (string, error) { calls++; return "synthetic-token", nil },
		Keyring: func(_, _ string) (string, error) { calls++; return "synthetic-keyring", nil },
	})
	if err != nil || value != "literal-value" || calls != 0 {
		t.Fatalf("value = %q, err = %v, source calls = %d", value, err, calls)
	}
}
