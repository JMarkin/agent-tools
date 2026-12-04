package configcmd

import (
	"errors"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/secret"
)

// stubKeyring swaps both keyring sources, so no test reaches a real one.
func stubKeyring(t *testing.T, rbw, keychain secret.Lookup) {
	t.Helper()
	previous := keyringLookups
	keyringLookups.rbw, keyringLookups.keychain = rbw, keychain
	t.Cleanup(func() { keyringLookups = previous })
}

// missing is a lookup that answers nothing.
func missing(_, _ string) (string, error) { return "", errors.New("not found") }

// credentialsAdapter lists the given credentials, whatever the location.
func credentialsAdapter(t *testing.T, creds ...secret.Credential) Adapter {
	t.Helper()
	a := newAdapter(t, nil)
	a.Credentials = func(config.Location) ([]secret.Credential, error) { return creds, nil }
	return a
}

func TestAuthStatusPrintsEverySourceWithoutAValue(t *testing.T) {
	t.Setenv("JCONF_WORK_TOKEN", "s3cr3t-env")
	stubKeyring(t,
		func(_, _ string) (string, error) { return "", secret.ErrLocked },
		func(_, _ string) (string, error) { return "", errors.New("no keychain") })
	a := credentialsAdapter(t, secret.Credential{
		Name: "targets.work.token", EnvName: "JCONF_WORK_TOKEN", Service: "jconf",
		Account: "work", ConfigKey: "targets.work.token", ConfigValue: "from-file",
		Trusted: true, Required: true,
	})

	stdout, stderr, err := runTool(t, a, "auth", "status")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"credential: targets.work.token (required)",
		"  rbw: jconf/work - locked",
		"  security: jconf/work - unavailable",
		"  env: JCONF_WORK_TOKEN - selected",
		"  file: targets.work.token - not tried",
		"",
	}, "\n")
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want the payload on stdout only", stderr)
	}
	for _, leak := range []string{"s3cr3t-env", "from-file"} {
		if strings.Contains(stdout+stderr, leak) {
			t.Errorf("output printed the value %q", leak)
		}
	}
}

func TestAuthStatusMarksAnUntrustedConfig(t *testing.T) {
	stubKeyring(t, missing, missing)
	a := credentialsAdapter(t, secret.Credential{
		Name: "targets.other.token", EnvName: "JCONF_OTHER_TOKEN", Service: "jconf",
		Account: "other", ConfigKey: "targets.other.token",
	})

	stdout, _, err := runTool(t, a, "auth", "status")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"credential: targets.other.token (optional)",
		"  rbw: jconf/other - not applicable (untrusted config)",
		"  security: jconf/other - not applicable (untrusted config)",
		"  env: JCONF_OTHER_TOKEN - not applicable (untrusted config)",
		"  file: targets.other.token - unavailable",
		"",
	}, "\n")
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

func TestAuthStatusExitCodeFollowsRequiredCredentials(t *testing.T) {
	source := func(_, _ string) (string, error) { return "value", nil }
	stubKeyring(t, missing, missing)
	required := secret.Credential{Name: "a.password", Service: "tool", Account: "a", ConfigKey: "a.password", Trusted: true, Required: true}
	optional := secret.Credential{Name: "b.password", Service: "tool", Account: "b", ConfigKey: "b.password", Trusted: true}

	tests := []struct {
		name    string
		creds   []secret.Credential
		rbw     secret.Lookup
		wantErr errs.Code
	}{
		{name: "nothing configured", wantErr: errs.OK},
		{name: "required answered", creds: []secret.Credential{required}, rbw: source, wantErr: errs.OK},
		{name: "required unanswered", creds: []secret.Credential{required}, rbw: missing, wantErr: errs.Config},
		{name: "optional unanswered", creds: []secret.Credential{optional}, rbw: missing, wantErr: errs.OK},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stubKeyring(t, test.rbw, missing)
			a := credentialsAdapter(t, test.creds...)
			_, _, err := runTool(t, a, "auth", "status")
			if got := errs.CodeOf(err); got != test.wantErr {
				t.Fatalf("code = %d (%v), want %d", got, err, test.wantErr)
			}
			if err != nil && !strings.Contains(err.Error(), test.creds[0].Name) {
				t.Errorf("err = %q, want the credential named", err)
			}
		})
	}
}
