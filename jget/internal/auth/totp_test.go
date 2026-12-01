package auth

import (
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// rfc6238Secret is the RFC 6238 appendix B seed, base32 encoded.
const rfc6238Secret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

func TestTOTPMatchesRFC6238(t *testing.T) {
	cases := []struct {
		unix int64
		code string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1111111111, "050471"},
		{1234567890, "005924"},
		{2000000000, "279037"},
		{20000000000, "353130"},
	}
	for _, tc := range cases {
		at := time.Unix(tc.unix, 0).UTC()
		code, err := TOTP(rfc6238Secret, at)
		if err != nil {
			t.Fatalf("time %d: %v", tc.unix, err)
		}
		if code != tc.code {
			t.Fatalf("time %d: code = %s, want %s", tc.unix, code, tc.code)
		}
	}
}

func TestTOTPAcceptsGroupedSecret(t *testing.T) {
	grouped := "gezd gnbv gy3t qojq gezd gnbv gy3t qojq"
	at := time.Unix(59, 0).UTC()
	plain, err := TOTP(rfc6238Secret, at)
	if err != nil {
		t.Fatal(err)
	}
	spaced, err := TOTP(grouped, at)
	if err != nil {
		t.Fatalf("grouped secret rejected: %v", err)
	}
	if spaced != plain {
		t.Fatalf("grouped code = %s, want %s", spaced, plain)
	}
}

func TestTOTPRejectsBadSecret(t *testing.T) {
	if _, err := TOTP("not base32!", time.Now()); err == nil {
		t.Fatal("expected an error")
	} else if code := errs.CodeOf(err); code != errs.Usage {
		t.Fatalf("code = %d, want usage", code)
	}
}
