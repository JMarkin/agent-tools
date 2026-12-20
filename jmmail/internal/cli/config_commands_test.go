package cli

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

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

// mailConfig writes the fixture as the XDG config file and returns its path.
func mailConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), config.Tool.Dir, config.Tool.File)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(mailFixture), 0o600); err != nil {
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
func mail(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = ExecuteArgs(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestConfigImportedAccounts(t *testing.T) {
	configHome(t)
	path := mailConfig(t)
	if err := os.Rename(path, filepath.Join(filepath.Dir(path), "accounts.toml")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("import=['accounts.toml']"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := mail(t, "config", "show")
	if code != 0 || strings.Contains(out+stderr, mailPassword) || !strings.Contains(out, "accounts.work.password = <masked>") {
		t.Fatal("imported password not masked")
	}
	creds, err := accountCredentials(libconfig.Location{Path: path})
	if err != nil || len(creds) != 2 || creds[0].Trusted || creds[1].Trusted {
		t.Fatalf("project account trust: %v", err)
	}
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
	mailConfig(t)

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
	path := mailConfig(t)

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
	mailConfig(t)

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

// noConsole refuses a controlling terminal, so a test never opens a real one.
func noConsole(t *testing.T) {
	t.Helper()
	previous := libconfig.OpenConsole
	libconfig.OpenConsole = func(io.Writer) (*libconfig.Console, error) {
		return nil, errors.New("/dev/tty is not a terminal")
	}
	t.Cleanup(func() { libconfig.OpenConsole = previous })
}

// subcommand reports the named child of cmd, nil when it is absent.
func subcommand(cmd *cobra.Command, name string) *cobra.Command {
	for _, child := range cmd.Commands() {
		if child.Name() == name {
			return child
		}
	}
	return nil
}

func TestConfigInitIsRegisteredAndNeedsATerminal(t *testing.T) {
	home := configHome(t)
	noConsole(t)

	configCmd := subcommand(newRoot(&bytes.Buffer{}), "config")
	if subcommand(configCmd, "init") == nil {
		t.Fatal("jmmail has required fields, so config init must be registered")
	}

	code, out, stderr := mail(t, "config", "init")
	if code != errs.CodeConfig {
		t.Fatalf("code = %d, want %d (stderr %s)", code, errs.CodeConfig, stderr)
	}
	requireContains(t, stderr, "no config at "+filepath.Join(home, "config", config.Tool.Dir, config.Tool.File))
	requireAbsent(t, out+stderr, "Account name")
	if _, err := os.Stat(filepath.Join(home, "config")); !os.IsNotExist(err) {
		t.Errorf("a refused init created %s", filepath.Join(home, "config"))
	}
}

func TestConfigInitKeepsAnExistingFile(t *testing.T) {
	configHome(t)
	noConsole(t)
	path := mailConfig(t)

	code, _, stderr := mail(t, "config", "init")
	if code != errs.CodeConfig {
		t.Fatalf("code = %d, want %d (stderr %s)", code, errs.CodeConfig, stderr)
	}
	requireContains(t, stderr, path)
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	requireContains(t, string(body), "accounts.corp") // the fixture, not a new file
}

func TestConfigInitAsksOnlyForWhatHasNoDefault(t *testing.T) {
	keys := make([]string, 0, len(initFields))
	for _, field := range initFields {
		keys = append(keys, field.Key)
	}
	if got := strings.Join(keys, ","); got != "account,protocol,email,endpoint,password" {
		t.Fatalf("ask order = %q, want the five fields jmmail cannot default", got)
	}
	if !initFields[4].Secret {
		t.Error("the password must be read with echo off")
	}
	for _, answer := range []string{"", "work.mail", "work mail", "work/mail"} {
		if validAccountName(answer) {
			t.Errorf("account name %q accepted, want it rejected", answer)
		}
	}
	for _, answer := range []string{"EWS", "imap"} {
		if !validProtocol(answer) {
			t.Errorf("protocol %q rejected, want it accepted", answer)
		}
	}
	if validEmail("user") || validEmail("@example.com") || !validEmail("user@example.com") {
		t.Error("email validation does not require a local part and a domain")
	}
}

// buildInitFrom renders one wizard answer set and loads it back, so the test reads
// the document the way a run does.
func buildInitFrom(t *testing.T, answers map[string]string) (*config.Account, []libconfig.SetupNotice, string) {
	t.Helper()
	body, notices, err := buildInit(answers)
	if err != nil {
		t.Fatalf("build init: %v", err)
	}
	path := filepath.Join(t.TempDir(), config.Tool.File)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("the wizard wrote a config the loader rejects: %v\n%s", err, body)
	}
	account, err := cfg.Account("")
	if err != nil {
		t.Fatalf("the wizard must make the account the default one: %v", err)
	}
	return account, notices, string(body)
}

func TestBuildInitKeepsLoadDefaultsOutOfTheFile(t *testing.T) {
	account, notices, text := buildInitFrom(t, map[string]string{
		fieldAccount: "work", fieldProtocol: "IMAP", fieldEmail: "user@example.com",
		fieldEndpoint: "imap.example.com", fieldPassword: mailPassword,
	})
	if account.Protocol != "imap" || account.IMAP == nil || account.IMAP.Host != "imap.example.com" {
		t.Fatalf("account = %+v, want the imap endpoint", account)
	}
	if account.Password != mailPassword {
		t.Fatal("the wizard dropped the password")
	}
	if account.KeychainService != config.DefaultKeychainService || account.IMAP.Port != config.DefaultIMAPPort {
		t.Errorf("the loader did not apply its defaults: %+v", account)
	}
	for _, unwanted := range []string{"folders", "body_days", "keychain_service", "max_cached_mime"} {
		requireAbsent(t, text, unwanted)
	}
	if len(notices) != 1 || !strings.Contains(notices[0].Message, "rbw add jmmail user@example.com") {
		t.Fatalf("notices = %v, want the keyring hint", notices)
	}
	if !strings.Contains(notices[0].Message, "JMMMAIL_WORK_PASSWORD") {
		t.Errorf("notice = %q, want the environment variable named", notices[0].Message)
	}
}

func TestBuildInitWritesTheEndpointOfTheChosenProtocol(t *testing.T) {
	account, _, text := buildInitFrom(t, map[string]string{
		fieldAccount: "corp", fieldProtocol: "ews", fieldEmail: "corp@example.com",
		fieldEndpoint: "https://mail.example.com/EWS/Exchange.asmx", fieldPassword: mailPassword,
	})
	if account.EWS == nil || account.EWS.URL != "https://mail.example.com/EWS/Exchange.asmx" {
		t.Fatalf("account = %+v, want the ews endpoint", account)
	}
	if account.IMAP != nil {
		t.Errorf("an ews account got an imap section:\n%s", text)
	}
}

func TestAccountCredentialsListOnePasswordPerAccount(t *testing.T) {
	configHome(t)
	mailConfig(t)
	loc, err := config.Locate("")
	if err != nil {
		t.Fatalf("locate: %v", err)
	}

	creds, err := accountCredentials(loc)
	if err != nil {
		t.Fatalf("credentials: %v", err)
	}
	if len(creds) != 2 {
		t.Fatalf("creds = %+v, want one per account", creds)
	}
	corp, work := creds[0], creds[1]
	if corp.Name != "accounts.corp.password" || work.Name != "accounts.work.password" {
		t.Fatalf("order = %q, %q, want lexicographic account names", corp.Name, work.Name)
	}
	if work.Service != "work-keyring" || work.Account != "user@example.com" {
		t.Errorf("work keyring identity = %q/%q, want the account's service and e-mail", work.Service, work.Account)
	}
	if corp.Service != config.DefaultKeychainService {
		t.Errorf("corp service = %q, want the default keyring service", corp.Service)
	}
	if work.EnvName != "JMMMAIL_WORK_PASSWORD" || corp.EnvName != "JMMMAIL_CORP_PASSWORD" {
		t.Errorf("env names = %q, %q", work.EnvName, corp.EnvName)
	}
	for _, cred := range creds {
		if !cred.Required {
			t.Errorf("%s is optional, but a run needs its mailbox password", cred.Name)
		}
		if !cred.Trusted {
			t.Errorf("%s of a user-level config is untrusted", cred.Name)
		}
	}
	if work.ConfigValue != mailPassword {
		t.Error("the file source cannot answer for the password it holds")
	}
}

func TestAccountCredentialsSkipAMissingFileAndUntrustTheProjectOne(t *testing.T) {
	home := configHome(t)
	loc, err := config.Locate("")
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	creds, err := accountCredentials(loc)
	if err != nil || creds != nil {
		t.Fatalf("creds = %+v, err = %v, want none for a missing file", creds, err)
	}

	project := filepath.Join(home, config.Tool.Project, config.Tool.File)
	if err := os.MkdirAll(filepath.Dir(project), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(project, []byte(mailFixture), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	loc, err = config.Locate("")
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	creds, err = accountCredentials(loc)
	if err != nil {
		t.Fatalf("credentials: %v", err)
	}
	if len(creds) != 2 || creds[0].Trusted {
		t.Fatalf("creds = %+v, want untrusted credentials of a project file", creds)
	}
}

func TestAuthStatusIsRegistered(t *testing.T) {
	configCmd := subcommand(newRoot(&bytes.Buffer{}), "config")
	auth := subcommand(newRoot(&bytes.Buffer{}), "auth")
	if auth == nil || subcommand(auth, "status") == nil {
		t.Fatal("auth status is missing although jmmail lists credentials")
	}
	if subcommand(configCmd, "show") == nil {
		t.Fatal("config show is missing")
	}
}

func TestCredentialInventoryRejectsMalformedReference(t *testing.T) {
	configHome(t)
	path := mailConfig(t)
	body := strings.ReplaceAll(mailFixture, mailPassword, "{{nope:private-value}}")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	creds, err := accountCredentials(libconfig.Location{Path: path, Trusted: true})
	if err == nil || !strings.Contains(err.Error(), ".password") || strings.Contains(err.Error(), "private-value") || len(creds) != 0 {
		t.Fatalf("credentials = %+v, err = %v", creds, err)
	}
}
