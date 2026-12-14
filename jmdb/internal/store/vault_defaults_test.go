package store

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/pelletier/go-toml/v2"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
)

func TestVaultAdapterDefaultsToKV2(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/kv/data/item" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"data":{"data":{"token":"fixture-value"}}}`))
	}))
	defer server.Close()
	var data contents
	body := "[vault]\naddress = " + `"` + server.URL + `"` + "\n[vault.backends.dev]\naddress = " + `"` + server.URL + `"` + "\n"
	if err := toml.Unmarshal([]byte(body), &data); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"vault", "vault.dev"} {
		got, err := ref.Expand("token", "{{"+source+":kv/item#token}}", ref.Options{
			Trusted: true, Vaults: data.Vault.into(), Token: func() (string, error) { return "fixture-token", nil },
		})
		if err != nil || got != "fixture-value" {
			t.Fatalf("%s: Expand = %q, %v", source, got, err)
		}
	}
}
