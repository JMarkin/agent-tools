package secret

import (
	"errors"
	"testing"
)

func TestResolvePrefersEnv(t *testing.T) {
	t.Setenv("JMMMAIL_WORK_PASSWORD", "from-env")
	keychain := func(_, _ string) (string, error) { return "from-keychain", nil }
	if got := Resolve("JMMMAIL_WORK_PASSWORD", "jmmail", "user@example.com", "from-config", keychain); got != "from-env" {
		t.Errorf("got %q, want from-env", got)
	}
}

func TestResolveFallsBackToKeychain(t *testing.T) {
	t.Setenv("JMMMAIL_WORK_PASSWORD", "")
	keychain := func(_, _ string) (string, error) { return "from-keychain", nil }
	if got := Resolve("JMMMAIL_WORK_PASSWORD", "jmmail", "user@example.com", "from-config", keychain); got != "from-keychain" {
		t.Errorf("got %q, want from-keychain", got)
	}
}

func TestResolveFallsBackToConfig(t *testing.T) {
	t.Setenv("JMMMAIL_WORK_PASSWORD", "")
	keychain := func(_, _ string) (string, error) { return "", errors.New("not found") }
	if got := Resolve("JMMMAIL_WORK_PASSWORD", "jmmail", "user@example.com", "from-config", keychain); got != "from-config" {
		t.Errorf("got %q, want from-config", got)
	}
}

func TestResolveSkipsKeychainWithoutService(t *testing.T) {
	t.Setenv("JMMMAIL_WORK_PASSWORD", "")
	keychain := func(_, _ string) (string, error) { return "from-keychain", nil }
	if got := Resolve("JMMMAIL_WORK_PASSWORD", "", "user@example.com", "from-config", keychain); got != "from-config" {
		t.Errorf("got %q, want from-config", got)
	}
}

func TestResolveWithoutAnySource(t *testing.T) {
	t.Setenv("JMMMAIL_WORK_PASSWORD", "")
	if got := Resolve("JMMMAIL_WORK_PASSWORD", "jmmail", "user@example.com", "", nil); got != "" {
		t.Errorf("got %q, want an empty password", got)
	}
}
