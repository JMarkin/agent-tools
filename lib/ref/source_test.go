package ref

import (
	"errors"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

func TestFromEnv(t *testing.T) {
	t.Setenv("REF_SOURCE_TEST", "from-env")
	got, err := fromEnv("REF_SOURCE_TEST")
	if err != nil || got != "from-env" {
		t.Fatalf("fromEnv = (%q, %v)", got, err)
	}

	t.Setenv("REF_SOURCE_BLANK", "")
	got, err = fromEnv("REF_SOURCE_BLANK")
	if err == nil || got != "" {
		t.Fatalf("an empty variable read as (%q, %v), want a miss", got, err)
	}
	if code := errs.CodeOf(err); code != errs.Config {
		t.Fatalf("code = %d, want %d", code, errs.Config)
	}
}

func TestFromKeyringSplitsServiceAndAccount(t *testing.T) {
	var service, account string
	lookup := func(s, a string) (string, error) {
		service, account = s, a
		return "from-keyring", nil
	}
	got, err := fromKeyring(lookup, "jmdb/prod/primary")
	if err != nil || got != "from-keyring" {
		t.Fatalf("fromKeyring = (%q, %v)", got, err)
	}
	if service != "jmdb" || account != "prod/primary" {
		t.Fatalf("lookup(%q, %q): the account must keep its own slashes", service, account)
	}
}

func TestFromKeyringKeepsTheLockIdentifiable(t *testing.T) {
	lookup := func(string, string) (string, error) { return "", secret.ErrLocked }
	_, err := fromKeyring(lookup, "jmdb/prod")
	// The report and the resolver both name the manual unlock from this.
	if !errors.Is(err, secret.ErrLocked) {
		t.Fatalf("error %v no longer carries secret.ErrLocked", err)
	}
	if !contains(err.Error(), "rbw unlock") {
		t.Fatalf("error %q lost the unlock hint", err)
	}
}

func TestFromKeyringMissesReportAConfigError(t *testing.T) {
	lookup := func(string, string) (string, error) { return "", nil }
	if _, err := fromKeyring(lookup, "jmdb/prod"); errs.CodeOf(err) != errs.Config {
		t.Fatalf("err = %v, want a config error", err)
	}
	if _, err := fromKeyring(nil, "jmdb/prod"); errs.CodeOf(err) != errs.Config {
		t.Fatalf("err = %v with no keyring, want a config error", err)
	}
}

func contains(haystack, needle string) bool {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}
