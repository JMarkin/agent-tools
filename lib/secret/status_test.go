package secret

import (
	"errors"
	"testing"
)

// counted wraps a lookup answer and counts the calls it got.
type counted struct {
	value string
	err   error
	calls int
}

func (c *counted) lookup(_, _ string) (string, error) {
	c.calls++
	return c.value, c.err
}

func credential() Credential {
	return Credential{
		Name:        "accounts.work.password",
		EnvName:     "JMMMAIL_WORK_PASSWORD",
		Service:     "jmmail",
		Account:     "user@example.com",
		ConfigKey:   "accounts.work.password",
		ConfigValue: "from-config",
		Trusted:     true,
		Required:    true,
	}
}

func TestStatusReportsTheSourcesInOrder(t *testing.T) {
	rbw := &counted{err: errors.New("missing")}
	keychain := &counted{err: errors.New("missing")}
	result := Status(credential(), rbw.lookup, keychain.lookup)

	wantSources := []Source{SourceRBW, SourceSecurity, SourceEnv, SourceFile}
	if len(result.Sources) != len(wantSources) {
		t.Fatalf("sources = %v, want %v", result.Sources, wantSources)
	}
	for i, want := range wantSources {
		if result.Sources[i].Source != want {
			t.Errorf("source %d = %q, want %q", i, result.Sources[i].Source, want)
		}
	}
	if result.Selected != SourceFile {
		t.Errorf("selected = %q, want file", result.Selected)
	}
}

func TestStatusStates(t *testing.T) {
	locked := errors.New("boom")
	tests := []struct {
		name         string
		rbwValue     string
		rbwErr       error
		keychainVal  string
		keychainErr  error
		envValue     string
		configValue  string
		trusted      bool
		wantStates   [4]string
		wantSelected Source
		wantRBWCalls int
		wantSecCalls int
	}{
		{
			name: "nothing answers", rbwErr: locked, keychainErr: locked, trusted: true,
			wantStates:   [4]string{StateUnavailable, StateUnavailable, StateUnavailable, StateUnavailable},
			wantRBWCalls: 1, wantSecCalls: 1,
		},
		{
			name: "rbw wins", rbwValue: "from-rbw", keychainVal: "from-keychain", envValue: "from-env", configValue: "from-config", trusted: true,
			wantStates:   [4]string{StateSelected, StateNotTried, StateNotTried, StateNotTried},
			wantSelected: SourceRBW, wantRBWCalls: 1,
		},
		{
			name: "security answers second", rbwErr: locked, keychainVal: "from-keychain", envValue: "from-env", configValue: "from-config", trusted: true,
			wantStates:   [4]string{StateUnavailable, StateSelected, StateNotTried, StateNotTried},
			wantSelected: SourceSecurity, wantRBWCalls: 1, wantSecCalls: 1,
		},
		{
			name: "environment answers third", rbwErr: locked, keychainErr: locked, envValue: "from-env", configValue: "from-config", trusted: true,
			wantStates:   [4]string{StateUnavailable, StateUnavailable, StateSelected, StateNotTried},
			wantSelected: SourceEnv, wantRBWCalls: 1, wantSecCalls: 1,
		},
		{
			name: "file answers last", rbwErr: locked, keychainErr: locked, configValue: "from-config", trusted: true,
			wantStates:   [4]string{StateUnavailable, StateUnavailable, StateUnavailable, StateSelected},
			wantSelected: SourceFile, wantRBWCalls: 1, wantSecCalls: 1,
		},
		{
			name: "locked rbw advances", rbwErr: ErrLocked, keychainVal: "from-keychain", trusted: true,
			wantStates:   [4]string{StateLocked, StateSelected, StateNotTried, StateNotTried},
			wantSelected: SourceSecurity, wantRBWCalls: 1, wantSecCalls: 1,
		},
		{
			name: "locked everywhere", rbwErr: ErrLocked, keychainErr: ErrLocked, trusted: true,
			wantStates:   [4]string{StateLocked, StateLocked, StateUnavailable, StateUnavailable},
			wantRBWCalls: 1, wantSecCalls: 1,
		},
		{
			name: "untrusted config marks the lookups not applicable", rbwValue: "from-rbw", keychainVal: "from-keychain", envValue: "from-env", configValue: "from-config", trusted: false,
			wantStates:   [4]string{StateNotApplicable, StateNotApplicable, StateNotApplicable, StateSelected},
			wantSelected: SourceFile,
		},
		{
			name: "untrusted config without a value", rbwValue: "from-rbw", envValue: "from-env", trusted: false,
			wantStates: [4]string{StateNotApplicable, StateNotApplicable, StateNotApplicable, StateUnavailable},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := credential()
			c.Trusted = tt.trusted
			c.ConfigValue = tt.configValue
			t.Setenv("JMMMAIL_WORK_PASSWORD", tt.envValue)
			rbw := &counted{value: tt.rbwValue, err: tt.rbwErr}
			keychain := &counted{value: tt.keychainVal, err: tt.keychainErr}

			result := Status(c, rbw.lookup, keychain.lookup)

			for i, want := range tt.wantStates {
				if got := result.Sources[i].State; got != want {
					t.Errorf("source %q state = %q, want %q", result.Sources[i].Source, got, want)
				}
			}
			if result.Selected != tt.wantSelected {
				t.Errorf("selected = %q, want %q", result.Selected, tt.wantSelected)
			}
			if rbw.calls != tt.wantRBWCalls {
				t.Errorf("rbw calls = %d, want %d", rbw.calls, tt.wantRBWCalls)
			}
			if keychain.calls != tt.wantSecCalls {
				t.Errorf("security calls = %d, want %d", keychain.calls, tt.wantSecCalls)
			}
		})
	}
}

func TestStatusKeepsNoValue(t *testing.T) {
	t.Setenv("JMMMAIL_WORK_PASSWORD", "from-env")
	c := credential()
	rbw := &counted{err: ErrLocked}
	keychain := &counted{err: errors.New("missing")}

	result := Status(c, rbw.lookup, keychain.lookup)

	if result.Credential.ConfigValue != "" {
		t.Fatalf("result carries the config value %q", result.Credential.ConfigValue)
	}
	if result.Credential.Required != c.Required || result.Credential.Name != c.Name || result.Credential.Trusted != c.Trusted {
		t.Fatalf("result credential = %+v", result.Credential)
	}
}

func TestStatusNamesEverySource(t *testing.T) {
	c := credential()
	result := Status(c, (&counted{err: ErrLocked}).lookup, (&counted{err: ErrLocked}).lookup)
	want := []string{"jmmail", "jmmail", "JMMMAIL_WORK_PASSWORD", "accounts.work.password"}
	for i, name := range want {
		if result.Sources[i].Name != name {
			t.Errorf("source %q name = %q, want %q", result.Sources[i].Source, result.Sources[i].Name, name)
		}
	}
}

func TestStatusNeverUsesChain(t *testing.T) {
	previous := Chain
	Chain = func(_, _ string) (string, error) {
		t.Error("Status must use its own lookups, not Chain")
		return "from-chain", nil
	}
	t.Cleanup(func() { Chain = previous })

	Status(credential(), (&counted{value: "from-rbw"}).lookup, (&counted{err: errors.New("missing")}).lookup)
}
