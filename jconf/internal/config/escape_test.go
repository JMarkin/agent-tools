package config

import "testing"

func TestResolveTokenKeepsEscapedLiteral(t *testing.T) {
	stubKeychain(t, "")
	t.Setenv(TokenEnv("unit"), "")
	for _, trusted := range []bool{false, true} {
		target := &Target{Name: "unit", Token: "{{{env:NOT_A_LOOKUP}}"}
		if err := target.ResolveToken("", trusted); err != nil || target.Secret() != "{{env:NOT_A_LOOKUP}}" {
			t.Fatalf("trusted %t: Secret = %q, err = %v", trusted, target.Secret(), err)
		}
	}
}
