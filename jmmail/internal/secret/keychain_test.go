package secret

import (
	"errors"
	"strings"
	"testing"
)

// fakeSecurity answers like the macOS `security` binary, recording the lookup.
func fakeSecurity(t *testing.T, password string, record *[]string) {
	t.Helper()
	original := runSecurity
	runSecurity = func(args ...string) ([]byte, error) {
		if record != nil {
			*record = append(*record, strings.Join(args, " "))
		}
		if password == "" {
			return nil, errors.New("security: item not found")
		}
		return []byte(password + "\n"), nil
	}
	t.Cleanup(func() { runSecurity = original })
}

func TestKeychainTrimsTheTrailingNewline(t *testing.T) {
	fakeSecurity(t, "pa55word", nil)
	got, err := Keychain("jmmail", "user@example.com")
	if err != nil {
		t.Fatalf("keychain: %v", err)
	}
	if got != "pa55word" {
		t.Fatalf("password = %q", got)
	}
}

func TestKeychainQueriesServiceAndAccount(t *testing.T) {
	var record []string
	fakeSecurity(t, "pa55word", &record)

	if _, err := Keychain("jmmail", "user@example.com"); err != nil {
		t.Fatalf("keychain: %v", err)
	}
	if len(record) != 1 {
		t.Fatalf("lookups = %v", record)
	}
	for _, want := range []string{"find-generic-password", "-s jmmail", "-a user@example.com", "-w"} {
		if !strings.Contains(record[0], want) {
			t.Errorf("lookup misses %q: %s", want, record[0])
		}
	}
}

func TestKeychainReportsAMissingItem(t *testing.T) {
	fakeSecurity(t, "", nil)
	if _, err := Keychain("jmmail", "user@example.com"); err == nil {
		t.Fatal("a missing item must fail")
	}
}

func TestResolvePrefersTheEnvironment(t *testing.T) {
	fakeSecurity(t, "keychain-secret", nil)
	t.Setenv("JMMMAIL_WORK_PASSWORD", "env-secret")

	got := Resolve("JMMMAIL_WORK_PASSWORD", "jmmail", "user@example.com", "config-secret", Keychain)
	if got != "env-secret" {
		t.Fatalf("resolved = %q", got)
	}
}

func TestResolveFallsBackToTheKeychain(t *testing.T) {
	fakeSecurity(t, "keychain-secret", nil)
	t.Setenv("JMMMAIL_WORK_PASSWORD", "")

	got := Resolve("JMMMAIL_WORK_PASSWORD", "jmmail", "user@example.com", "config-secret", Keychain)
	if got != "keychain-secret" {
		t.Fatalf("resolved = %q", got)
	}
}

func TestResolveFallsBackToTheConfig(t *testing.T) {
	fakeSecurity(t, "", nil)
	t.Setenv("JMMMAIL_WORK_PASSWORD", "")

	got := Resolve("JMMMAIL_WORK_PASSWORD", "jmmail", "user@example.com", "config-secret", Keychain)
	if got != "config-secret" {
		t.Fatalf("resolved = %q", got)
	}
}

func TestResolveWithoutAnySource(t *testing.T) {
	t.Setenv("JMMMAIL_WORK_PASSWORD", "")

	if got := Resolve("JMMMAIL_WORK_PASSWORD", "", "", "", nil); got != "" {
		t.Fatalf("resolved = %q", got)
	}
}
