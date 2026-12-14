package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pelletier/go-toml/v2"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/ref"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return path
}

func TestLoadAppliesDefaults(t *testing.T) {
	path := writeConfig(t, `
default_account = "work"

[accounts.work]
email = "user@example.com"

[accounts.work.ews]
url = "https://mail.example.com/EWS/Exchange.asmx"
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	account, err := cfg.Account("")
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.Protocol != DefaultProtocol {
		t.Errorf("protocol = %q, want %q", account.Protocol, DefaultProtocol)
	}
	if len(account.Folders) != 2 || account.Folders[0] != "Inbox" || account.Folders[1] != "Sent" {
		t.Errorf("folders = %v, want Inbox+Sent", account.Folders)
	}
	if account.BodyDays != DefaultBodyDays || account.SyncInterval != DefaultSyncInterval {
		t.Errorf("sync defaults = %d/%s", account.BodyDays, account.SyncInterval)
	}
}

func TestLoadRequiresEndpoint(t *testing.T) {
	path := writeConfig(t, `
[accounts.broken]
email = "user@example.com"
`)
	if _, err := Load(path); err == nil {
		t.Fatal("expected an error for a missing ews.url")
	} else if errs.Code(err) != errs.CodeConfig {
		t.Errorf("code = %d, want %d", errs.Code(err), errs.CodeConfig)
	}
}

func TestLoadIMAPDefaults(t *testing.T) {
	path := writeConfig(t, `
[accounts.mail]
protocol = "imap"
email = "user@example.com"

[accounts.mail.imap]
host = "imap.example.com"
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	imap := cfg.Accounts["mail"].IMAP
	if imap.Port != DefaultIMAPPort {
		t.Errorf("port = %d, want %d", imap.Port, DefaultIMAPPort)
	}
	if imap.Username != "user@example.com" {
		t.Errorf("username = %q, want the email", imap.Username)
	}
	if imap.TLS != "implicit" {
		t.Errorf("tls = %q, want implicit", imap.TLS)
	}
}

func TestLoadRejectsUnknownProtocol(t *testing.T) {
	path := writeConfig(t, `
[accounts.odd]
protocol = "pop3"
email = "user@example.com"
`)
	if _, err := Load(path); err == nil {
		t.Fatal("expected an error for an unknown protocol")
	}
}

func TestMissingConfig(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "absent.toml"))
	if errs.Code(err) != errs.CodeConfig {
		t.Fatalf("code = %d, want %d", errs.Code(err), errs.CodeConfig)
	}
}

func TestLoginCandidates(t *testing.T) {
	withoutDomain := &Account{Email: "user@example.com", EWS: &EWS{URL: "https://x.example.com"}}
	want := []string{"user@example.com", "user"}
	assertStrings(t, withoutDomain.LoginCandidates(), want)

	withDomain := &Account{Email: "user@example.com", EWS: &EWS{Domain: "EXAMPLE"}}
	want = []string{"user@example.com", "user", `EXAMPLE\user`}
	assertStrings(t, withDomain.LoginCandidates(), want)
}

func TestEnvPasswordName(t *testing.T) {
	account := &Account{Name: "work-mail"}
	if got := account.EnvPasswordName(); got != "JMMMAIL_WORK_MAIL_PASSWORD" {
		t.Errorf("env name = %q", got)
	}
}

func TestPlaintextPasswordWarning(t *testing.T) {
	const secret = "pa55word-example"
	cases := []struct {
		name     string
		mode     os.FileMode
		password bool
		want     string
	}{
		{"group-readable with password", 0o644, true, "warn"},
		{"private with password", 0o600, true, "silent"},
		{"group-readable without password", 0o644, false, "silent"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := "[accounts.work]\nprotocol = \"imap\"\nemail = \"user@example.com\"\n"
			if tc.password {
				body += "password = \"" + secret + "\"\n"
			}
			body += "\n[accounts.work.imap]\nhost = \"imap.example.com\"\n"
			path := writeConfig(t, body)
			if err := os.Chmod(path, tc.mode); err != nil {
				t.Fatalf("chmod: %v", err)
			}
			cfg, err := Load(path)
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			got := cfg.PlaintextPasswordWarning(path)
			if tc.want == "silent" {
				if got != "" {
					t.Fatalf("warning = %q, want none", got)
				}
				return
			}
			if !strings.Contains(got, path) || !strings.Contains(got, "chmod 600") {
				t.Fatalf("warning = %q, want path and chmod 600", got)
			}
			if strings.Contains(got, secret) {
				t.Fatalf("warning leaks the password: %q", got)
			}
		})
	}
}

func TestPlaintextPasswordWarningWithoutFileInfo(t *testing.T) {
	path := writeConfig(t, "[accounts.work]\nemail = \"user@example.com\"\npassword = \"pa55word-example\"\n\n[accounts.work.ews]\nurl = \"https://mail.example.com/EWS/Exchange.asmx\"\n")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if got := cfg.PlaintextPasswordWarning(path); got != "" {
		t.Fatalf("warning = %q, want none without file info", got)
	}
}

func TestLoadRejectsAnInvalidCacheSize(t *testing.T) {
	cases := []struct{ name, size string }{
		{"unparseable", "1MiX"},
		{"negative", "-5MiB"},
		{"overflow", "99999999999999999999"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeConfig(t, `
[accounts.mail]
protocol = "imap"
email = "user@example.com"
max_cached_mime = "`+tc.size+`"

[accounts.mail.imap]
host = "imap.example.com"
`)
			_, err := Load(path)
			if errs.Code(err) != errs.CodeConfig {
				t.Fatalf("code = %d, want %d (%v)", errs.Code(err), errs.CodeConfig, err)
			}
			if !strings.Contains(err.Error(), "max_cached_mime") || !strings.Contains(err.Error(), `"mail"`) {
				t.Fatalf("error must name the account and the setting: %v", err)
			}
		})
	}
}

func TestLoadKeepsAnExplicitZeroCacheSize(t *testing.T) {
	path := writeConfig(t, `
[accounts.mail]
protocol = "imap"
email = "user@example.com"
max_cached_mime = "0"

[accounts.mail.imap]
host = "imap.example.com"
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	account := cfg.Accounts["mail"]
	if account.MaxCachedMIME != "0" {
		t.Fatalf("setting = %q, want the explicit zero kept", account.MaxCachedMIME)
	}
}

func TestAccountUnknownName(t *testing.T) {
	cfg := &Config{Accounts: map[string]*Account{"work": {Name: "work"}}}
	if _, err := cfg.Account("other"); errs.Code(err) != errs.CodeConfig {
		t.Fatalf("code = %d, want %d", errs.Code(err), errs.CodeConfig)
	}
}

// isolateConfig empties the search: no env override, no XDG file, no home file.
func isolateConfig(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	t.Setenv(EnvPath, "")
	return home
}

func TestLocatePrefersTheProjectDirectory(t *testing.T) {
	home := isolateConfig(t)
	work := filepath.Join(home, "repo")
	project := filepath.Join(work, ".jmmail")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(project, "config.toml"), []byte("[accounts.work]\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Chdir(work)

	location, err := Locate("")
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	if want := filepath.Join(".jmmail", "config.toml"); location.Path != want {
		t.Errorf("path = %q, want %q", location.Path, want)
	}
	if location.Trusted {
		t.Error("a config discovered in the project directory must stay untrusted")
	}
}

func TestLocateTrustsExplicitAndEnvironmentPaths(t *testing.T) {
	home := isolateConfig(t)
	path := filepath.Join(home, "explicit.toml")
	if err := os.WriteFile(path, []byte("[accounts.work]\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	fromFlag, err := Locate(path)
	if err != nil {
		t.Fatalf("locate flag: %v", err)
	}
	if !fromFlag.Explicit || !fromFlag.Trusted || fromFlag.Path != path {
		t.Errorf("flag location = %+v, want an explicit trusted %q", fromFlag, path)
	}

	t.Setenv(EnvPath, path)
	fromEnv, err := Locate("")
	if err != nil {
		t.Fatalf("locate env: %v", err)
	}
	if !fromEnv.Explicit || !fromEnv.Trusted || fromEnv.Path != path {
		t.Errorf("env location = %+v, want an explicit trusted %q", fromEnv, path)
	}
}

func TestLocateFallsBackToXDG(t *testing.T) {
	home := isolateConfig(t)
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "jmmail", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte("[accounts.work]\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Chdir(home)

	location, err := Locate("")
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	if location.Path != path || !location.Trusted {
		t.Errorf("location = %+v, want a trusted %q", location, path)
	}
}

func TestLocateReportsAMissingConfig(t *testing.T) {
	home := isolateConfig(t)
	t.Chdir(home)

	location, err := Locate("")
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	if !location.Missing || location.Trusted {
		t.Errorf("location = %+v, want missing and untrusted", location)
	}
}

func assertStrings(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

// vaultBody is a config with a [vault] table and one named backend.
const vaultBody = `
default_account = "work"

[accounts.work]
protocol = "imap"
email = "user@example.com"

[accounts.work.imap]
host = "imap.example.com"

[vault]
address = "https://vault.example.com"
namespace = "team"
kv = 1
timeout = "9s"

[vault.backends.dev]
address = "https://dev.example.com"
`

func TestVaultDecodesBackends(t *testing.T) {
	cfg, err := Load(writeConfig(t, vaultBody))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	backends := cfg.Vault.Into(true)
	if len(backends) != 2 {
		t.Fatalf("backends = %d, want the default one and dev", len(backends))
	}
	def := backends[ref.DefaultBackend]
	if def.Address != "https://vault.example.com" || def.Namespace != "team" || def.Version != 1 {
		t.Errorf("default backend = %+v", def)
	}
	if def.Timeout != 9*time.Second {
		t.Errorf("timeout = %v, want 9s", def.Timeout)
	}
	// A backend that names no engine version or timeout keeps the documented defaults.
	dev := backends["dev"]
	if dev.Version != 2 || dev.Timeout != ref.DefaultTimeout {
		t.Errorf("dev backend = %+v, want KV v2 and the default timeout", dev)
	}
}

func TestVaultRefusesAnUnknownEngineVersion(t *testing.T) {
	body := strings.Replace(vaultBody, "kv = 1", "kv = 3", 1)
	_, err := Load(writeConfig(t, body))
	if err == nil {
		t.Fatal("Load accepted kv = 3")
	}
	if errs.Code(err) != errs.CodeConfig {
		t.Errorf("code = %d, want %d", errs.Code(err), errs.CodeConfig)
	}
}

// FR-012: a project-local file may reference a backend but never declare one.
func TestUntrustedConfigDeclaresNoVaultBackend(t *testing.T) {
	cfg, err := Load(writeConfig(t, vaultBody))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if backends := cfg.Vault.Into(false); len(backends) != 0 {
		t.Fatalf("an untrusted config declared %d vault backends", len(backends))
	}
}

// An empty [vault] table must stay out of a rendered config, so a file a user
// already has is never rewritten with a table they never wrote.
func TestEmptyVaultStaysOutOfTheRenderedConfig(t *testing.T) {
	body, err := toml.Marshal(Config{})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(body), "vault") {
		t.Errorf("rendered config = %q, want no [vault] table", body)
	}
}
