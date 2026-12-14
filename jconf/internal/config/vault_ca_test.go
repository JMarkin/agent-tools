package config

import (
	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
	"github.com/pelletier/go-toml/v2"
	"testing"
)

func TestVaultCAFilePropagation(t *testing.T) {
	var data Config
	if err := toml.Unmarshal([]byte(`[vault]
address = "https://vault.example"
ca_file = "missing-default-ca"
[vault.backends.dev]
address = "https://dev.example"
ca_file = "missing-named-ca"
`), &data); err != nil {
		t.Fatal(err)
	}
	backends, err := data.Vault.backends(true)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{ref.DefaultBackend: "missing-default-ca", "dev": "missing-named-ca"} {
		if got := backends[name].CAFile; got != want {
			t.Errorf("backend %q CAFile = %q, want %q", name, got, want)
		}
	}
}
