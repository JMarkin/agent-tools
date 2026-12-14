package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	liblog "git.jmarkin.ru/jmarkin/agent-tools/lib/log"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

// useKeychain answers vault lookups from memory, so no test reads the OS keychain.
func useKeychain(t *testing.T) {
	t.Helper()
	previous := keychainLookup
	keychainLookup = func(_, _ string) (string, error) { return "keychain-secret", nil }
	t.Cleanup(func() { keychainLookup = previous })
}

// imapAccount is a minimal account with no password of its own.
func imapAccount() *config.Account {
	return &config.Account{
		Name:            "work",
		Protocol:        "imap",
		Email:           "user@example.com",
		KeychainService: config.DefaultKeychainService,
		IMAP:            &config.IMAP{Host: "imap.example.com"},
	}
}

func TestUntrustedConfigGetsNoEnvOrKeychainSecret(t *testing.T) {
	useKeychain(t)
	t.Setenv("JMMMAIL_WORK_PASSWORD", "env-secret")

	if got, _, _ := accountPassword(imapAccount(), config.VaultConfig{}, false); got != "" {
		t.Fatalf("password = %q, want none from an untrusted config", got)
	}
}

func TestUntrustedConfigKeepsItsOwnPassword(t *testing.T) {
	useKeychain(t)
	t.Setenv("JMMMAIL_WORK_PASSWORD", "env-secret")
	acc := imapAccount()
	acc.Password = "file-secret"

	if got, _, _ := accountPassword(acc, config.VaultConfig{}, false); got != "file-secret" {
		t.Fatalf("password = %q, want the file value", got)
	}
}

func TestTrustedConfigFallsBackToTheKeychain(t *testing.T) {
	useKeychain(t)
	t.Setenv("JMMMAIL_WORK_PASSWORD", "")

	if got, _, _ := accountPassword(imapAccount(), config.VaultConfig{}, true); got != "keychain-secret" {
		t.Fatalf("password = %q, want the keychain value", got)
	}
}

// The keyring outranks the environment, so a filled keyring hides the variable.
func TestTrustedConfigPrefersTheKeychain(t *testing.T) {
	useKeychain(t)
	t.Setenv("JMMMAIL_WORK_PASSWORD", "env-secret")

	if got, _, _ := accountPassword(imapAccount(), config.VaultConfig{}, true); got != "keychain-secret" {
		t.Fatalf("password = %q, want the keychain value", got)
	}
}

// A keyring with nothing to answer leaves the environment as the next source.
func TestTrustedConfigUsesTheEnvironmentWhenTheKeyringIsEmpty(t *testing.T) {
	previous := keychainLookup
	keychainLookup = func(_, _ string) (string, error) { return "", errors.New("not found") }
	t.Cleanup(func() { keychainLookup = previous })
	t.Setenv("JMMMAIL_WORK_PASSWORD", "env-secret")

	if got, _, _ := accountPassword(imapAccount(), config.VaultConfig{}, true); got != "env-secret" {
		t.Fatalf("password = %q, want the env value", got)
	}
}

// A locked vault is reported with the manual fix: the tool never unlocks it.
func TestLockedKeyringNamesTheManualUnlock(t *testing.T) {
	previous := keychainLookup
	keychainLookup = func(_, _ string) (string, error) { return "", secret.ErrLocked }
	t.Cleanup(func() { keychainLookup = previous })
	t.Setenv("JMMMAIL_WORK_PASSWORD", "")

	_, err := connectAccount(imapAccount(), config.VaultConfig{}, true, liblog.Logger{})
	if errs.Code(err) != errs.CodeConfig {
		t.Fatalf("code = %d, want %d (%v)", errs.Code(err), errs.CodeConfig, err)
	}
	requireContains(t, err.Error(), "rbw unlock")
	requireContains(t, err.Error(), "your own terminal")
}

func TestUnavailableKeyringKeepsThePlainDiagnostic(t *testing.T) {
	previous := keychainLookup
	keychainLookup = func(_, _ string) (string, error) { return "", errors.New("no rbw") }
	t.Cleanup(func() { keychainLookup = previous })
	t.Setenv("JMMMAIL_WORK_PASSWORD", "")

	_, err := connectAccount(imapAccount(), config.VaultConfig{}, true, liblog.Logger{})
	if errs.Code(err) != errs.CodeConfig {
		t.Fatalf("code = %d, want %d (%v)", errs.Code(err), errs.CodeConfig, err)
	}
	requireContains(t, err.Error(), "JMMMAIL_WORK_PASSWORD")
	requireAbsent(t, err.Error(), "rbw unlock")
}

// The untrusted case must fail loud, name the variable and the flag, and create
// nothing, so a cloned repository never gets a password.
func TestUntrustedConfigWithoutPasswordHintsTheFlag(t *testing.T) {
	dir := t.TempDir()
	project := filepath.Join(dir, ".jmmail")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	body := "default_account = \"work\"\n\n[accounts.work]\nprotocol = \"imap\"\n" +
		"email = \"user@example.com\"\n\n[accounts.work.imap]\nhost = \"imap.example.com\"\n"
	if err := os.WriteFile(filepath.Join(project, "config.toml"), []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Chdir(dir)
	t.Setenv("JMMMAIL_CONFIG", "")
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("JMMMAIL_WORK_PASSWORD", "env-secret")

	var stdout, stderr bytes.Buffer
	if code := ExecuteArgs([]string{"sync"}, &stdout, &stderr); code != errs.CodeConfig {
		t.Fatalf("code = %d, want %d (stderr %s)", code, errs.CodeConfig, stderr.String())
	}
	requireContains(t, stderr.String(), "JMMMAIL_WORK_PASSWORD")
	requireContains(t, stderr.String(), "--config")
	if _, err := os.Stat(filepath.Join(dir, "xdg")); !os.IsNotExist(err) {
		t.Errorf("a failed run must create nothing, xdg dir = %v", err)
	}
}

// TestReferenceResolvesFromTheEnvironment covers FR-002: the config names the
// source, so the command sees the value that source holds.
func TestReferenceResolvesFromTheEnvironment(t *testing.T) {
	previous := keychainLookup
	keychainLookup = func(_, _ string) (string, error) { return "", errors.New("not found") }
	t.Cleanup(func() { keychainLookup = previous })
	t.Setenv("JMMMAIL_TEST_REF_PASSWORD", "from-env")
	acc := imapAccount()
	acc.Password = "{{env:JMMMAIL_TEST_REF_PASSWORD}}"

	got, _, err := accountPassword(acc, config.VaultConfig{}, true)
	if err != nil || got != "from-env" {
		t.Fatalf("accountPassword = (%q, %v), want the referenced value", got, err)
	}
}

// An explicit reference is what the config asks for, so it outranks the keychain
// that would otherwise answer first.
func TestReferenceWinsOverTheKeychain(t *testing.T) {
	useKeychain(t)
	t.Setenv("JMMMAIL_TEST_REF_PASSWORD", "from-env")
	acc := imapAccount()
	acc.Password = "{{env:JMMMAIL_TEST_REF_PASSWORD}}"

	got, _, err := accountPassword(acc, config.VaultConfig{}, true)
	if err != nil || got != "from-env" {
		t.Fatalf("accountPassword = (%q, %v), want the reference, not the keychain", got, err)
	}
}

// A reference that does not answer is a failure, never an empty password: the
// command must not open a backend with no credential.
func TestAnUnresolvableReferenceFailsLoudly(t *testing.T) {
	useKeychain(t)
	t.Setenv("JMMMAIL_TEST_ABSENT", "")
	acc := imapAccount()
	acc.Password = "{{env:JMMMAIL_TEST_ABSENT}}"

	_, err := connectAccount(acc, config.VaultConfig{}, true, liblog.Logger{})
	if err == nil {
		t.Fatal("connectAccount opened a backend on a reference with no value")
	}
	if errs.Code(err) != errs.CodeConfig {
		t.Errorf("code = %d, want %d (%v)", errs.Code(err), errs.CodeConfig, err)
	}
	requireContains(t, err.Error(), "JMMMAIL_TEST_ABSENT")
}

// FR-016: a config that arrived with a clone gets no keyring secret, and a
// reference naming one is refused before any lookup.
func TestUntrustedConfigRefusesAKeyringReference(t *testing.T) {
	useKeychain(t)
	acc := imapAccount()
	acc.Password = "{{keyring:jmmail/work}}"

	_, err := connectAccount(acc, config.VaultConfig{}, false, liblog.Logger{})
	if err == nil {
		t.Fatal("an untrusted config resolved a keyring reference")
	}
	if errs.Code(err) != errs.CodeConfig {
		t.Errorf("code = %d, want %d (%v)", errs.Code(err), errs.CodeConfig, err)
	}
	requireContains(t, err.Error(), "working directory")
}
