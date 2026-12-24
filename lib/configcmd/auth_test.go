package configcmd

import (
	"errors"
	"net/http"
	"os"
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
			if err != nil && !strings.Contains(err.Error(), "auth secrets") {
				t.Errorf("err = %q, want the hint to send the user to `auth secrets`", err)
			}
		})
	}
}

func TestAuthStatusChecksReferencesThroughProductionWiring(t *testing.T) {
	previous := http.DefaultTransport
	http.DefaultTransport = rejectStatusHTTP{t: t}
	t.Cleanup(func() { http.DefaultTransport = previous })
	for _, tc := range []struct {
		name, reference, env, state string
		trusted, required           bool
		locked                      bool
	}{
		{"missing env", "{{env:STATUS_TEST_SECRET}}", "", secret.StateUnavailable, true, true, false},
		{"empty env optional", "{{env:STATUS_TEST_SECRET}}", "", secret.StateUnavailable, true, false, false},
		{"present env", "{{env:STATUS_TEST_SECRET}}", "hidden-env-value", secret.StateSelected, true, true, false},
		{"default vault", "{{vault:kv/work#token}}", "", secret.StateSelected, true, true, false},
		{"named vault", "{{vault.work:kv/work#token}}", "", secret.StateSelected, true, true, false},
		{"second named vault", "{{vault.other:kv/work#token}}", "", secret.StateSelected, true, true, false},
		{"unknown vault", "{{vault.unknown:kv/work#token}}", "", secret.StateUnavailable, true, true, false},
		{"empty vault", "{{vault.empty:kv/work#token}}", "", secret.StateUnavailable, true, true, false},
		{"locked keyring", "{{keyring:tool/work}}", "", secret.StateLocked, true, true, true},
		{"keyring", "{{keyring:tool/work}}", "", secret.StateSelected, true, true, false},
		{"untrusted keyring", "{{keyring:tool/work}}", "", secret.StateNotApplicable, false, true, true},
		{"untrusted env", "{{env:STATUS_TEST_SECRET}}", "hidden-env-value", secret.StateNotApplicable, false, true, false},
		{"untrusted vault", "{{vault:kv/work#token}}", "", secret.StateNotApplicable, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("STATUS_TEST_SECRET", tc.env)
			if tc.name == "missing env" {
				if err := os.Unsetenv("STATUS_TEST_SECRET"); err != nil {
					t.Fatal(err)
				}
			}
			calls := 0
			stubKeyring(t, func(_, _ string) (string, error) {
				calls++
				if tc.locked {
					return "", secret.ErrLocked
				}
				return "hidden-keyring-value", nil
			}, missing)
			a := credentialsAdapter(t, secret.Credential{Name: "work.token", ConfigKey: "work.token", Ref: tc.reference, Trusted: tc.trusted, Required: tc.required})
			path := userPath(t, a)
			if !tc.trusted {
				path = projectPath(a)
			}
			writeFile(t, path, "[vault]\naddress = 'http://127.0.0.1:1'\nca_cert = '/no-such-ca'\n[vault.backends.work]\naddress = 'http://127.0.0.1:1'\n[vault.backends.other]\naddress = 'http://127.0.0.1:2'\n[vault.backends.empty]\naddress = ''\n")
			stdout, stderr, err := runTool(t, a, "auth", "status")
			wantCode := errs.OK
			if tc.required && tc.state != secret.StateSelected {
				wantCode = errs.Config
			}
			if errs.CodeOf(err) != wantCode || !strings.Contains(stdout, tc.reference+" - "+tc.state) {
				t.Fatalf("code = %d, err = %v, stdout = %q; want %d/%s", errs.CodeOf(err), err, stdout, wantCode, tc.state)
			}
			wantCalls := 0
			if tc.trusted && strings.HasPrefix(tc.reference, "{{keyring:") {
				wantCalls = 1
			}
			if calls != wantCalls {
				t.Fatalf("keyring calls = %d, want %d", calls, wantCalls)
			}
			if strings.Contains(stdout+stderr, "hidden-") {
				t.Fatal("report leaked a secret")
			}
			if tc.locked && tc.trusted && (err == nil || !strings.Contains(err.Error(), "rbw unlock")) {
				t.Fatalf("missing unlock hint: %v", err)
			}
		})
	}
}

type rejectStatusHTTP struct{ t *testing.T }

func (r rejectStatusHTTP) RoundTrip(*http.Request) (*http.Response, error) {
	r.t.Error("auth status made an HTTP request")
	return nil, errors.New("status must not contact Vault")
}

func TestAuthStatusReferenceKeyringChain(t *testing.T) {
	for _, tc := range []struct {
		name          string
		rbw, keychain secret.Lookup
		state         string
		calls         int
	}{
		{"rbw wins", func(_, _ string) (string, error) { return "hidden-rbw", nil }, missing, secret.StateSelected, 0},
		{"keychain fallback", missing, func(_, _ string) (string, error) { return "hidden-keychain", nil }, secret.StateSelected, 1},
		{"locked rbw fallback", func(_, _ string) (string, error) { return "", secret.ErrLocked }, func(_, _ string) (string, error) { return "hidden-keychain", nil }, secret.StateSelected, 1},
		{"locked keychain", missing, func(_, _ string) (string, error) { return "", secret.ErrLocked }, secret.StateLocked, 1},
		{"no answer", missing, missing, secret.StateUnavailable, 1},
		{"empty answer", func(_, _ string) (string, error) { return "", nil }, func(_, _ string) (string, error) { return "", nil }, secret.StateUnavailable, 1},
		{"absent backends", nil, nil, secret.StateUnavailable, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			stubKeyring(t, tc.rbw, func(service, account string) (string, error) {
				calls++
				if service != "tool" || account != "work" {
					t.Fatalf("lookup = %s/%s", service, account)
				}
				if tc.keychain == nil {
					return "", nil
				}
				return tc.keychain(service, account)
			})
			a := credentialsAdapter(t, secret.Credential{Name: "work.token", Ref: "{{keyring:tool/work}}", Trusted: true, Required: true})
			out, diagnostic, err := runTool(t, a, "auth", "status")
			wantCode := errs.Config
			if tc.state == secret.StateSelected {
				wantCode = errs.OK
			}
			if errs.CodeOf(err) != wantCode || !strings.Contains(out, " - "+tc.state+"\n") || calls != tc.calls {
				t.Fatalf("err=%v, stdout=%q, keychain calls=%d", err, out, calls)
			}
			if strings.Contains(out+diagnostic, "hidden-") {
				t.Fatal("report leaked a secret")
			}
		})
	}
}

func TestAuthStatusUsesOnlySelectedDocumentBackends(t *testing.T) {
	stubKeyring(t, missing, missing)
	t.Setenv("VAULT_ADDR", "http://127.0.0.1:1")
	a := credentialsAdapter(t, secret.Credential{Name: "work.token", Ref: "{{vault:kv/work#token}}", Trusted: true, Required: true})
	writeFile(t, userPath(t, a), "[vault]\naddress = 'http://127.0.0.1:1'\n")
	selected := projectPath(a)
	writeFile(t, selected, "[vault.backends.other]\naddress = 'http://127.0.0.1:2'\n")
	out, _, err := runTool(t, a, "--config", selected, "auth", "status")
	if errs.CodeOf(err) != errs.Config || !strings.Contains(out, " - unavailable\n") {
		t.Fatalf("err=%v, stdout=%q", err, out)
	}
}
