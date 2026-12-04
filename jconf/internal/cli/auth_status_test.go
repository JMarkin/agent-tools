package cli

import (
	"os"
	"path/filepath"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/config"
	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

// TestTargetCredentialsMapsEverySource checks the adapter's credential table: the
// key path, the variable, the keyring pair, and the default target as the only
// required one.
func TestTargetCredentialsMapsEverySource(t *testing.T) {
	path := filepath.Join(t.TempDir(), config.ProjectFile)
	body := "default = \"work\"\n\n" +
		"[targets.work]\nurl = \"https://work.example.com\"\ntoken = \"work-token\"\n\n" +
		"[targets.lab]\nurl = \"https://lab.example.com\"\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	loc := libconfig.Location{Path: path, Trusted: true}

	creds, err := targetCredentials(loc)
	if err != nil {
		t.Fatalf("targetCredentials: %v", err)
	}
	want := []secret.Credential{
		{
			Name: "targets.lab.token", EnvName: "JCONF_LAB_TOKEN", Service: config.KeychainService,
			Account: "lab", ConfigKey: "targets.lab.token", Trusted: true,
		},
		{
			Name: "targets.work.token", EnvName: "JCONF_WORK_TOKEN", Service: config.KeychainService,
			Account: "work", ConfigKey: "targets.work.token", ConfigValue: "work-token",
			Trusted: true, Required: true,
		},
	}
	if len(creds) != len(want) {
		t.Fatalf("credentials = %d, want one per target, sorted by name", len(creds))
	}
	for i, got := range creds {
		if got != want[i] {
			t.Errorf("credential %d = %+v, want %+v", i, got, want[i])
		}
	}
}

// TestTargetCredentialsFollowTheLocationTrust covers FR-015: a discovered config
// may not answer from the environment or the keyring.
func TestTargetCredentialsFollowTheLocationTrust(t *testing.T) {
	path := filepath.Join(t.TempDir(), config.ProjectFile)
	if err := os.WriteFile(path, []byte("[targets.work]\nurl = \"https://w.example.com\"\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	creds, err := targetCredentials(libconfig.Location{Path: path})
	if err != nil {
		t.Fatalf("targetCredentials: %v", err)
	}
	if len(creds) != 1 || creds[0].Trusted {
		t.Fatalf("credentials = %+v, want one untrusted entry", creds)
	}
}

// TestTargetCredentialsOnAMissingFile covers the empty answer: no file, no credential.
func TestTargetCredentialsOnAMissingFile(t *testing.T) {
	creds, err := targetCredentials(libconfig.Location{Path: filepath.Join(t.TempDir(), "absent.toml")})
	if err != nil {
		t.Fatalf("targetCredentials: %v", err)
	}
	if len(creds) != 0 {
		t.Fatalf("credentials = %+v, want none", creds)
	}
}

// TestAuthStatusWithNothingConfigured covers the wiring: the command exists, prints
// no block, and exits 0 without asking any keyring (there is nothing to look up).
func TestAuthStatusWithNothingConfigured(t *testing.T) {
	clearConfig(t)
	code, stdout, stderr := run(t, "auth", "status")
	if code != int(errs.OK) {
		t.Fatalf("code = %d, want %d (%q)", code, errs.OK, stderr)
	}
	if stdout != "" || stderr != "" {
		t.Fatalf("stdout %q stderr %q, want no payload and no diagnostic", stdout, stderr)
	}
}
