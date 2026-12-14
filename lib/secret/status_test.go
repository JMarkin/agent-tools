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
	result := Status(credential(), rbw.lookup, keychain.lookup, nil)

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

			result := Status(c, rbw.lookup, keychain.lookup, nil)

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

	result := Status(c, rbw.lookup, keychain.lookup, nil)

	if result.Credential.ConfigValue != "" {
		t.Fatalf("result carries the config value %q", result.Credential.ConfigValue)
	}
	if result.Credential.Required != c.Required || result.Credential.Name != c.Name || result.Credential.Trusted != c.Trusted {
		t.Fatalf("result credential = %+v", result.Credential)
	}
}

func TestStatusNamesEverySource(t *testing.T) {
	c := credential()
	result := Status(c, (&counted{err: ErrLocked}).lookup, (&counted{err: ErrLocked}).lookup, nil)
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

	Status(credential(), (&counted{value: "from-rbw"}).lookup, (&counted{err: errors.New("missing")}).lookup, nil)
}

// referenced is one credential whose config value is a reference.
func referenced() Credential {
	c := credential()
	c.Ref = "{{vault:kv/jmmail#password}}"
	c.ConfigValue = ""
	return c
}

func TestStatusReportsAReferenceWithoutThePrecedenceWalk(t *testing.T) {
	rbw := &counted{value: "from-rbw"}
	keychain := &counted{value: "from-keychain"}
	var seen string
	resolve := func(refText string) (string, error) {
		seen = refText
		return string(SourceVault), nil
	}

	result := Status(referenced(), rbw.lookup, keychain.lookup, resolve)

	if seen != "{{vault:kv/jmmail#password}}" {
		t.Fatalf("resolver saw %q", seen)
	}
	if rbw.calls != 0 || keychain.calls != 0 {
		t.Fatalf("the walk reached the keyring %d/%d times", rbw.calls, keychain.calls)
	}
	if len(result.Sources) != 1 || result.Sources[0].Source != SourceVault {
		t.Fatalf("sources = %+v, want one vault source", result.Sources)
	}
	if result.Sources[0].Name != referenced().Ref {
		t.Fatalf("name = %q, want the reference as written", result.Sources[0].Name)
	}
	if result.Sources[0].State != StateSelected || result.Selected != SourceVault {
		t.Fatalf("state = %q, selected = %q", result.Sources[0].State, result.Selected)
	}
	if result.Credential.ConfigValue != "" {
		t.Fatal("the resolved value reached the reported credential")
	}
}

func TestStatusReportsAnUnavailableReference(t *testing.T) {
	resolve := func(string) (string, error) {
		return "", errors.New("not a reference")
	}
	result := Status(referenced(), nil, nil, resolve)
	if result.Sources[0].State != StateUnavailable || result.Selected != "" {
		t.Fatalf("state = %q, selected = %q", result.Sources[0].State, result.Selected)
	}
}

func TestStatusReportsAnUntrustedReferenceAsNotApplicable(t *testing.T) {
	c := referenced()
	c.Trusted = false
	resolve := func(string) (string, error) {
		return string(SourceVault), nil
	}
	result := Status(c, nil, nil, resolve)
	if result.Sources[0].State != StateNotApplicable {
		t.Fatalf("state = %q, want not applicable", result.Sources[0].State)
	}
}

func TestStatusReportsAReferenceWithNoResolver(t *testing.T) {
	result := Status(referenced(), nil, nil, nil)
	if result.Sources[0].State != StateUnavailable || result.Selected != "" {
		t.Fatalf("state = %q, selected = %q", result.Sources[0].State, result.Selected)
	}
}

func TestReferenceStatusPrioritizesTrustAndLocked(t *testing.T) {
	for _, tc := range []struct {
		name    string
		trusted bool
		err     error
		want    string
	}{
		{"unavailable", true, errors.New("missing"), StateUnavailable},
		{"locked", true, errors.Join(errors.New("wrapped"), ErrLocked), StateLocked},
		{"untrusted locked", false, ErrLocked, StateNotApplicable},
		{"untrusted unavailable", false, errors.New("missing"), StateNotApplicable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := referenced()
			c.Trusted = tc.trusted
			lookup := &counted{value: "must not fall back"}
			result := Status(c, lookup.lookup, lookup.lookup, func(string) (string, error) {
				return "keyring", tc.err
			})
			if result.Sources[0].State != tc.want || result.Sources[0].Source != "keyring" || result.Selected != "" || lookup.calls != 0 {
				t.Fatalf("result = %+v, calls = %d", result, lookup.calls)
			}
		})
	}
}
