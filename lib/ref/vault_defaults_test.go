package ref

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

func TestReadVaultVersionDefaults(t *testing.T) {
	for _, backend := range []string{DefaultBackend, "dev"} {
		for _, version := range []int{0, 1, 2} {
			t.Run(backend+string(rune('0'+version)), func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					path, body := "/v1/kv/data/item", `{"data":{"data":{"token":"fixture-value"}}}`
					if version == 1 {
						path, body = "/v1/kv/item", `{"data":{"token":"fixture-value"}}`
					}
					if r.URL.Path != path {
						t.Errorf("path = %q, want %q", r.URL.Path, path)
					}
					_, _ = w.Write([]byte(body))
				}))
				defer server.Close()
				source := "vault"
				if backend != DefaultBackend {
					source += "." + backend
				}
				o := Options{Trusted: true, Vaults: map[string]Backend{backend: {
					Name: backend, Address: server.URL, Version: version,
				}}, Token: func() (string, error) { return "fixture-token", nil }}
				got, err := Expand("token", "{{"+source+":kv/item#token}}", o)
				if err != nil || got != "fixture-value" {
					t.Fatalf("Expand = %q, %v; want fixture value", got, err)
				}
			})
		}
	}
}

func TestReadVaultInvalidVersionBeforeToken(t *testing.T) {
	for _, version := range []int{-1, 3} {
		calls := 0
		o := Options{Trusted: true, Vaults: map[string]Backend{DefaultBackend: {
			Name: "default", Address: "https://vault.invalid", Version: version,
		}}, Token: func() (string, error) { calls++; return "", nil }}
		_, err := Expand("token", "{{vault:kv/item#token}}", o)
		if err == nil || errs.CodeOf(err) != errs.Config || calls != 0 {
			t.Errorf("version %d: error = %v, token calls = %d; want Config before lookup", version, err, calls)
		}
	}
}
