package cli

import (
	"maps"
	"reflect"
	"strings"
	"testing"
)

func vaultReportFixture() Config {
	return Config{Vault: VaultConfig{Token: "report-default-canary", Backends: map[string]VaultBackend{
		"private": {Token: "report-named-canary"}, "empty": {},
	}}}
}

func assertVaultReportMasked(t *testing.T, report string) {
	t.Helper()
	for _, value := range []string{"report-default-canary", "report-named-canary"} {
		if strings.Contains(report, value) {
			t.Fatal("Vault authentication token reached the report")
		}
	}
	if !strings.Contains(report, "REDACTED") {
		t.Fatal("Vault token mask missing")
	}
}

func TestRenderVaultTokenSnapshot(t *testing.T) {
	cfg := vaultReportFixture()
	before := cfg.Vault
	before.Backends = maps.Clone(cfg.Vault.Backends)
	for range 2 {
		report, err := cfg.Render()
		if err != nil {
			t.Fatal("render failed")
		}
		assertVaultReportMasked(t, report)
		if !reflect.DeepEqual(cfg.Vault, before) {
			t.Fatal("render mutated the original Vault configuration")
		}
	}
	empty := Config{Vault: VaultConfig{Backends: map[string]VaultBackend{"empty": {}}}}
	report, err := empty.Render()
	if err != nil || strings.Contains(report, "REDACTED") {
		t.Fatal("empty Vault tokens must remain empty")
	}
}

func TestPrintConfigVaultTokensRedacted(t *testing.T) {
	a := app{cfg: vaultReportFixture()}
	report, err := a.printableConfig()
	if err != nil {
		t.Fatal("printable configuration failed")
	}
	assertVaultReportMasked(t, report)
}

func TestDoctorConfigVaultTokensRedacted(t *testing.T) {
	a := app{cfg: vaultReportFixture()}
	report, err := a.redactedConfig()
	if err != nil {
		t.Fatal("doctor configuration failed")
	}
	assertVaultReportMasked(t, report)
}

// scrubURL drops the userinfo and the query of a URL before it reaches a
// message; SC-001 relies on this staying exactly as it is.
func TestScrubURLDropsCredentialAndQuery(t *testing.T) {
	for _, test := range []struct {
		name string
		in   string
		want string
	}{
		{"userinfo", "https://agent:s3cret@wiki.example/page", "https://wiki.example/page"},
		{"user only", "https://agent@wiki.example/page", "https://wiki.example/page"},
		{"query holding a token", "https://wiki.example/page?token=s3cret", "https://wiki.example/page"},
		{"fragment", "https://wiki.example/page#s3cret", "https://wiki.example/page"},
		{"nothing to strip", "https://wiki.example", "https://wiki.example"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := scrubURL(test.in); got != test.want {
				t.Fatalf("scrubURL(%q) = %q, want %q", test.in, got, test.want)
			}
		})
	}
}

// scrubRaw is the fallback for a URL that does not parse: it still has to lose
// the userinfo and the query before it reaches a message.
func TestScrubRawCoversUnparseableURLs(t *testing.T) {
	for _, test := range []struct{ name, in, want string }{
		{"userinfo and query", "https://agent:s3cret@host/page?token=x", "https://host/page"},
		{"no scheme", "agent:s3cret@host/page?token=x", "host/page"},
		{"only a query", "https://host/page?token=x", "https://host/page"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := scrubRaw(test.in); got != test.want {
				t.Fatalf("scrubRaw(%q) = %q, want %q", test.in, got, test.want)
			}
		})
	}
}

// TestRenderedConfigHidesTokens pins the --print-config guarantee: every token
// the config holds is replaced before it reaches stdout.
func TestRenderedConfigHidesTokens(t *testing.T) {
	c := Config{
		GitHub: GitHubConfig{Token: "gh-sentinel-token", Host: "github.example"},
		Confluence: ConfluenceConfig{Instances: []InstanceEntry{
			{URL: "https://wiki.example", Name: "wiki", Token: "conf-sentinel-token"},
		}},
		CodeHosts: []CodeHostEntry{
			{Kind: "gitlab", URL: "https://gitlab.example", Name: "gl", Token: "gl-sentinel-token"},
		},
		Proxy: "http://agent:proxy-sentinel@proxy.example:3128",
	}
	out, err := c.Render()
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	for _, secret := range []string{"gh-sentinel-token", "conf-sentinel-token", "gl-sentinel-token", "proxy-sentinel"} {
		if strings.Contains(out, secret) {
			t.Fatalf("rendered config carries %q: %s", secret, out)
		}
	}
	if !strings.Contains(out, "REDACTED") {
		t.Fatalf("no redaction marker in: %s", out)
	}
}
