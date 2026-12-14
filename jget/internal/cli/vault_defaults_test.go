package cli

import (
	"net/http"
	"net/http/httptest"
	"strconv"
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
	var cfg Config
	body := "[vault]\naddress = " + strconv.Quote(server.URL) + "\n[vault.backends.dev]\naddress = " + strconv.Quote(server.URL) + "\n"
	if err := toml.Unmarshal([]byte(body), &cfg); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"vault", "vault.dev"} {
		got, err := ref.Expand("token", "{{"+source+":kv/item#token}}", ref.Options{
			Trusted: true, Vaults: cfg.Vault.backends(true), Token: func() (string, error) { return "fixture-token", nil },
		})
		if err != nil || got != "fixture-value" {
			t.Fatalf("%s: Expand = %q, %v", source, got, err)
		}
	}
}
