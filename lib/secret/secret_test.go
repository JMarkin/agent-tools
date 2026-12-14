package secret

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
)

func TestResolvePrefersTheKeyring(t *testing.T) {
	t.Setenv("JMMMAIL_WORK_PASSWORD", "from-env")
	keychain := func(_, _ string) (string, error) { return "from-keychain", nil }
	if got, _ := Resolve("JMMMAIL_WORK_PASSWORD", "jmmail", "user@example.com", "from-config", keychain); got != "from-keychain" {
		t.Errorf("got %q, want from-keychain", got)
	}
}

func TestResolveFallsBackToEnv(t *testing.T) {
	t.Setenv("JMMMAIL_WORK_PASSWORD", "from-env")
	keychain := func(_, _ string) (string, error) { return "", errors.New("not found") }
	if got, _ := Resolve("JMMMAIL_WORK_PASSWORD", "jmmail", "user@example.com", "from-config", keychain); got != "from-env" {
		t.Errorf("got %q, want from-env", got)
	}
}

func TestResolveFallsBackToTheConfig(t *testing.T) {
	t.Setenv("JMMMAIL_WORK_PASSWORD", "")
	keychain := func(_, _ string) (string, error) { return "", ErrLocked }
	got, err := Resolve("JMMMAIL_WORK_PASSWORD", "jmmail", "user@example.com", "from-config", keychain)
	if got != "from-config" {
		t.Errorf("got %q, want from-config", got)
	}
	if !errors.Is(err, ErrLocked) {
		t.Errorf("err = %v, want ErrLocked so the caller can name the unlock", err)
	}
}

func TestResolveSkipsKeychainWithoutService(t *testing.T) {
	t.Setenv("JMMMAIL_WORK_PASSWORD", "")
	keychain := func(_, _ string) (string, error) { return "from-keychain", nil }
	if got, _ := Resolve("JMMMAIL_WORK_PASSWORD", "", "user@example.com", "from-config", keychain); got != "from-config" {
		t.Errorf("got %q, want from-config", got)
	}
}

func TestResolveSkipsKeychainWithoutAccount(t *testing.T) {
	t.Setenv("JMMMAIL_WORK_PASSWORD", "")
	keychain := func(_, _ string) (string, error) { t.Error("keyring must not be asked"); return "", nil }
	if got, err := Resolve("JMMMAIL_WORK_PASSWORD", "jmmail", "", "from-config", keychain); got != "from-config" || err != nil {
		t.Errorf("got %q, %v, want from-config, nil", got, err)
	}
}

func TestResolveUntrustedConfigAttachesNothing(t *testing.T) {
	t.Setenv("JMMMAIL_WORK_PASSWORD", "from-env")
	keychain := func(_, _ string) (string, error) { return "from-keychain", nil }
	if got, _ := Resolve("", "", "", "from-config", keychain); got != "from-config" {
		t.Errorf("got %q, want from-config", got)
	}
}

func TestResolveWithoutAnySource(t *testing.T) {
	t.Setenv("JMMMAIL_WORK_PASSWORD", "")
	if got, err := Resolve("JMMMAIL_WORK_PASSWORD", "jmmail", "user@example.com", "", nil); got != "" || err != nil {
		t.Errorf("got %q, %v, want an empty password and no error", got, err)
	}
}

// swapBackends answers both keyring backends and records the binary names called.
func swapBackends(t *testing.T, rbw, security func(call) (stdout, stderr []byte, err error)) *[]string {
	t.Helper()
	calls := &[]string{}
	previous := runKeyring
	runKeyring = func(_ context.Context, name string, args ...string) ([]byte, []byte, error) {
		*calls = append(*calls, name)
		current := call{name: name, args: args}
		if name == "rbw" {
			return rbw(current)
		}
		return security(current)
	}
	t.Cleanup(func() { runKeyring = previous })
	return calls
}

func TestChainAnswersInOrder(t *testing.T) {
	miss := errors.New("exit status 1")
	tests := []struct {
		name        string
		rbwOut      string
		rbwErr      error
		probeLocked bool
		securityOut string
		securityErr error
		want        string
		wantLocked  bool
		wantErr     bool
		wantCalls   string
	}{
		{name: "rbw hit", rbwOut: "from-rbw\n", want: "from-rbw", wantCalls: "rbw"},
		{name: "rbw miss, security hit", rbwErr: miss, securityOut: "from-security\n", want: "from-security", wantCalls: "rbw,rbw,security"},
		{name: "rbw locked, security hit", rbwErr: miss, probeLocked: true, securityOut: "from-security\n", want: "from-security", wantCalls: "rbw,rbw,security"},
		{name: "both miss", rbwErr: miss, securityErr: miss, wantErr: true, wantCalls: "rbw,rbw,security"},
		{name: "locked everywhere", rbwErr: miss, probeLocked: true, securityErr: miss, wantLocked: true, wantErr: true, wantCalls: "rbw,rbw,security"},
		{name: "missing binaries", rbwErr: exec.ErrNotFound, securityErr: exec.ErrNotFound, wantErr: true, wantCalls: "rbw,rbw,security"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := swapBackends(t,
				func(c call) ([]byte, []byte, error) {
					if len(c.args) > 0 && c.args[0] == "unlocked" {
						if tt.probeLocked {
							return nil, []byte(stderrAgentLocked), miss
						}
						return []byte("unlocked"), nil, nil
					}
					return []byte(tt.rbwOut), []byte(stderrPinentryIoctl), tt.rbwErr
				},
				func(call) ([]byte, []byte, error) { return []byte(tt.securityOut), nil, tt.securityErr },
			)
			got, err := chainLookup("jmmail", "user@example.com")
			if tt.wantErr != (err != nil) {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if locked := errors.Is(err, ErrLocked); locked != tt.wantLocked {
				t.Fatalf("locked = %v, want %v (err %v)", locked, tt.wantLocked, err)
			}
			if got != tt.want {
				t.Fatalf("value = %q, want %q", got, tt.want)
			}
			if joined := strings.Join(*calls, ","); joined != tt.wantCalls {
				t.Fatalf("calls = %v, want %s", joined, tt.wantCalls)
			}
		})
	}
}

func TestChainIsTheProductionLookup(t *testing.T) {
	if Chain == nil {
		t.Fatal("Chain must be set at package init")
	}
}
