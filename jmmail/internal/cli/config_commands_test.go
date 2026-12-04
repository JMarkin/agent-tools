package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// mailPassword is the plaintext secret every fixture carries.
const mailPassword = "pa55word-example"

const mailFixture = `
default_account = "work"
x_handwritten = 1

[accounts.work]
protocol = "imap"
email = "user@example.com"
password = "` + mailPassword + `"
keychain_service = "work-keyring"
body_days = 14

[accounts.work.imap]
host = "imap.example.com"

[accounts.corp]
protocol = "ews"
email = "corp@example.com"

[accounts.corp.ews]
url = "https://mail.example.com/EWS/Exchange.asmx"
domain = "CORP"
tls_skip_verify = true
`

// configHome points every jmmail directory at a fresh temp tree and returns it.
func configHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv(config.EnvPath, "")
	t.Chdir(home)
	return home
}

// mailConfig writes body as the XDG config file and returns its path.
func mailConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), config.Tool.Dir, config.Tool.File)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

// stubGit answers the secret-permission check without a repository: allowed means
// no work tree, which git cannot publish.
func stubGit(t *testing.T, allowed bool) {
	t.Helper()
	previous := libconfig.IgnoreState
	state := libconfig.GitState{}
	if !allowed {
		state = libconfig.GitState{InRepo: true}
	}
	libconfig.IgnoreState = func(string, string) libconfig.GitState { return state }
	t.Cleanup(func() { libconfig.IgnoreState = previous })
}

// mail runs one jmmail invocation and returns its code and streams.
func mail(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := ExecuteArgs(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestConfigPrintsDefaultsWithoutAFile(t *testing.T) {
	home := configHome(t)

	code, out, stderr := mail(t, "config")
	if code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, stderr)
	}
	requireContains(t, out, "path = "+filepath.Join(home, "config", "jmmail", "config.toml")+"\n")
	requireContains(t, out, `default_account = "" # default`)
	if _, err := os.Stat(filepath.Join(home, "config")); !os.IsNotExist(err) {
		t.Errorf("an inspection created %s", filepath.Join(home, "config"))
	}
}

func TestConfigShowsEveryAccountFieldAndMasksThePassword(t *testing.T) {
	configHome(t)
	mailConfig(t, mailFixture)

	code, out, stderr := mail(t, "config")
	if code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, stderr)
	}
	for _, want := range []string{
		`default_account = "work" # file`,
		`accounts.work.protocol = "imap" # file`,
		`accounts.work.email = "user@example.com" # file`,
		`accounts.work.keychain_service = "work-keyring" # file`,
		`accounts.work.body_days = 14 # file`,
		`accounts.work.password = <masked> # file`,
		`accounts.work.imap.host = "imap.example.com" # file`,
		`accounts.work.imap.port = 993 # default`,
		`accounts.work.folders[0] = "Inbox" # default`,
		`accounts.corp.ews.url = "https://mail.example.com/EWS/Exchange.asmx" # file`,
		`accounts.corp.ews.domain = "CORP" # file`,
		`accounts.corp.ews.tls_skip_verify = true # file`,
		`x_handwritten = 1 # file`,
	} {
		requireContains(t, out, want)
	}
	requireAbsent(t, out, mailPassword)
	requireAbsent(t, stderr, mailPassword)
}

func TestConfigSetAndUnsetKeepAnUnknownKey(t *testing.T) {
	configHome(t)
	stubGit(t, true)
	path := mailConfig(t, mailFixture)

	if code, _, stderr := mail(t, "config", "set", "default_account=home"); code != errs.CodeOK {
		t.Fatalf("set code = %d, stderr = %s", code, stderr)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	requireContains(t, string(body), "x_handwritten = 1")

	code, out, stderr := mail(t, "config")
	if code != errs.CodeOK {
		t.Fatalf("show code = %d, stderr = %s", code, stderr)
	}
	requireContains(t, out, `default_account = "home" # file`)
	requireContains(t, out, `x_handwritten = 1 # file`)

	if code, _, stderr := mail(t, "config", "unset", "accounts.work.body_days"); code != errs.CodeOK {
		t.Fatalf("unset code = %d, stderr = %s", code, stderr)
	}
	body, err = os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	requireAbsent(t, string(body), "body_days")
	requireContains(t, string(body), "x_handwritten = 1")
}

func TestConfigUnsetReportsAnAbsentKey(t *testing.T) {
	configHome(t)
	mailConfig(t, mailFixture)

	code, out, stderr := mail(t, "config", "unset", "accounts.work.max_cached_mime")
	if code != errs.CodeOK {
		t.Fatalf("code = %d, stderr = %s", code, stderr)
	}
	requireContains(t, stderr, "accounts.work.max_cached_mime is not set")
	requireAbsent(t, out, "accounts.work.max_cached_mime")
}

func TestConfigRefusesToWriteAPasswordToAPublishedFile(t *testing.T) {
	configHome(t)
	stubGit(t, false)

	code, out, stderr := mail(t, "config", "set", "accounts.work.password="+mailPassword)
	if code != errs.CodeConfig {
		t.Fatalf("code = %d, want %d (stderr %s)", code, errs.CodeConfig, stderr)
	}
	requireContains(t, stderr, "accounts.work.password")
	requireContains(t, stderr, "JMMMAIL_WORK_PASSWORD")
	requireAbsent(t, out+stderr, mailPassword)
}

func TestConfigScopes(t *testing.T) {
	home := configHome(t)
	local := filepath.Join(".", config.Tool.Project, config.Tool.File)
	global := filepath.Join(home, "config", config.Tool.Dir, config.Tool.File)

	if code, _, stderr := mail(t, "config", "set", "--local", "default_account=local",
		"accounts.work.email=worker@example.com", "accounts.work.protocol=ews",
		"accounts.work.ews.url=https://mail.example.com/EWS/Exchange.asmx"); code != errs.CodeOK {
		t.Fatalf("local set code = %d, stderr = %s", code, stderr)
	}
	body, err := os.ReadFile(local)
	if err != nil {
		t.Fatalf("read local config: %v", err)
	}
	requireContains(t, string(body), "default_account = 'local'")

	code, out, stderr := mail(t, "config", "path", "--local")
	if code != errs.CodeOK {
		t.Fatalf("path code = %d, stderr = %s", code, stderr)
	}
	if strings.TrimSpace(out) != local {
		t.Errorf("path --local = %q, want %q", out, local)
	}

	code, out, stderr = mail(t, "config", "--local")
	if code != errs.CodeOK {
		t.Fatalf("local show code = %d, stderr = %s", code, stderr)
	}
	requireContains(t, out, `default_account = "local" # file`)

	if code, _, stderr := mail(t, "config", "set", "--global", "default_account=global",
		"accounts.work.email=worker@example.com", "accounts.work.protocol=ews",
		"accounts.work.ews.url=https://mail.example.com/EWS/Exchange.asmx"); code != errs.CodeOK {
		t.Fatalf("global set code = %d, stderr = %s", code, stderr)
	}
	globalBody, err := os.ReadFile(global)
	if err != nil {
		t.Fatalf("read global config: %v", err)
	}
	requireContains(t, string(globalBody), "default_account = 'global'")
	kept, err := os.ReadFile(local)
	if err != nil {
		t.Fatalf("read local config: %v", err)
	}
	requireContains(t, string(kept), "default_account = 'local'")

	code, _, stderr = mail(t, "config", "set", "--local", "--global", "default_account=none")
	if code != int(liberrs.Usage) {
		t.Fatalf("conflict code = %d, want %d (stderr %s)", code, liberrs.Usage, stderr)
	}
	requireContains(t, stderr, "--global and --local cannot be combined")
}
