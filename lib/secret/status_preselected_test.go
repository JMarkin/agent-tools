package secret

import "testing"

func TestCredentialPreselected(t *testing.T) {
	for _, state := range []string{StateSelected, StateUnavailable, StateNotApplicable, StateLocked, StateNotTried} {
		t.Run(state, func(t *testing.T) {
			c := Credential{Name: "token", ConfigValue: "synthetic-private-input", Ref: "{{nope:ignored}}", Required: true,
				Preselected: &SourceStatus{Source: SourceEnv, Name: "JGET_WORK_TOKEN", State: state}}
			lookup := func(_, _ string) (string, error) { t.Error("preselected status performed a lookup"); return "", nil }
			resolve := func(string) (string, error) { t.Error("ignored reference was checked"); return "", nil }
			result := Status(c, lookup, lookup, resolve)
			if len(result.Sources) != 1 || result.Sources[0] != *c.Preselected {
				t.Error("wrong preselected metadata")
			}
			want := Source("")
			if state == StateSelected {
				want = SourceEnv
			}
			if result.Selected != want {
				t.Error("wrong selected source")
			}
			got := result.Credential
			if got.ConfigValue != "" || got.Ref != "" || got.Preselected != nil {
				t.Error("status retained private selection input")
			}
			if got.Name != c.Name || got.Required != c.Required || got.Trusted != c.Trusted {
				t.Error("credential identity changed")
			}
			if c.ConfigValue == "" || c.Ref == "" || c.Preselected == nil {
				t.Error("input was mutated")
			}
		})
	}
}
