package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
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

func TestAccountUnknownName(t *testing.T) {
	cfg := &Config{Accounts: map[string]*Account{"work": {Name: "work"}}}
	if _, err := cfg.Account("other"); errs.Code(err) != errs.CodeConfig {
		t.Fatalf("code = %d, want %d", errs.Code(err), errs.CodeConfig)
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
