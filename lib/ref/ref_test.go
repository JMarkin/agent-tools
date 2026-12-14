package ref

import (
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

func TestExpand(t *testing.T) {
	t.Setenv("REF_TEST_TOKEN", "from-env")
	t.Run("a literal is untouched and reads nothing", func(t *testing.T) {
		got, err := Expand("k", "hunter2", Options{})
		if err != nil || got != "hunter2" {
			t.Fatalf("Expand = (%q, %v), want the literal", got, err)
		}
	})

	t.Run("an env reference resolves", func(t *testing.T) {
		got, err := Expand("k", "{{env:REF_TEST_TOKEN}}", Options{Trusted: true})
		if err != nil || got != "from-env" {
			t.Fatalf("Expand = (%q, %v), want the environment value", got, err)
		}
	})

	t.Run("an unset variable is a miss, not empty", func(t *testing.T) {
		t.Setenv("REF_TEST_UNSET", "")
		got, err := Expand("k", "{{env:REF_TEST_UNSET}}", Options{Trusted: true})
		if err == nil || got != "" {
			t.Fatalf("Expand = (%q, %v), want a miss", got, err)
		}
		if code := errs.CodeOf(err); code != errs.Config {
			t.Fatalf("code = %d, want %d", code, errs.Config)
		}
	})

	t.Run("a keyring reference resolves", func(t *testing.T) {
		lookup := func(service, account string) (string, error) {
			if service != "jmdb" || account != "prod" {
				t.Fatalf("lookup(%q, %q)", service, account)
			}
			return "from-keyring", nil
		}
		got, err := Expand("k", "{{keyring:jmdb/prod}}", Options{Trusted: true, Keyring: lookup})
		if err != nil || got != "from-keyring" {
			t.Fatalf("Expand = (%q, %v), want the keyring value", got, err)
		}
	})

	t.Run("a locked keyring names the unlock", func(t *testing.T) {
		lookup := func(string, string) (string, error) { return "", secret.ErrLocked }
		_, err := Expand("k", "{{keyring:jmdb/prod}}", Options{Trusted: true, Keyring: lookup})
		if err == nil || !strings.Contains(err.Error(), "rbw unlock") {
			t.Fatalf("Expand error = %v, want the unlock hint", err)
		}
	})

	t.Run("a resolved value is registered for scrubbing", func(t *testing.T) {
		errs.ResetSecrets()
		t.Cleanup(errs.ResetSecrets)
		if _, err := Expand("k", "{{env:REF_TEST_TOKEN}}", Options{Trusted: true}); err != nil {
			t.Fatal(err)
		}
		if scrubbed := errs.Scrub("failed with from-env here"); strings.Contains(scrubbed, "from-env") {
			t.Fatalf("Scrub = %q, the value survived", scrubbed)
		}
	})

	t.Run("a reference resolves exactly once", func(t *testing.T) {
		t.Setenv("REF_TEST_INNER", "{{env:REF_TEST_TOKEN}}")
		got, err := Expand("k", "{{env:REF_TEST_INNER}}", Options{Trusted: true})
		if err != nil || got != "{{env:REF_TEST_TOKEN}}" {
			t.Fatalf("Expand = (%q, %v), want one pass with no recursion", got, err)
		}
	})
}

func TestExpandRefusesUntrustedConfig(t *testing.T) {
	calls := 0
	count := func(string, string) (string, error) {
		calls++
		return "from-keyring", nil
	}
	o := Options{Trusted: false, Keyring: count, Vaults: map[string]Backend{
		DefaultBackend: {Name: "default", Address: "http://127.0.0.1:1"},
	}, Token: func() (string, error) { return "token", nil }}

	for _, value := range []string{"{{env:PATH}}", "{{keyring:jmdb/prod}}", "{{vault:kv/x/y#password}}"} {
		t.Run(value, func(t *testing.T) {
			got, err := Expand("k", value, o)
			if err == nil || got != "" {
				t.Fatalf("Expand = (%q, %v), want a refusal", got, err)
			}
			if code := errs.CodeOf(err); code != errs.Config {
				t.Fatalf("code = %d, want %d", code, errs.Config)
			}
			if !strings.Contains(err.Error(), "working directory") {
				t.Fatalf("error %q does not explain the refusal", err)
			}
		})
	}
	if calls != 0 {
		t.Fatalf("the keyring was consulted %d times under an untrusted config", calls)
	}
}

func TestExpandSurvivesANilKeyring(t *testing.T) {
	_, err := Expand("k", "{{keyring:jmdb/prod}}", Options{Trusted: true})
	if err == nil {
		t.Fatal("Expand succeeded with no keyring configured")
	}
	if code := errs.CodeOf(err); code != errs.Config {
		t.Fatalf("code = %d, want %d", code, errs.Config)
	}
}
