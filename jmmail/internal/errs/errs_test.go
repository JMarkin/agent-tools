package errs

import (
	"errors"
	"strings"
	"testing"
)

func TestCodesMapToDocumentedExitValues(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"nil", nil, CodeOK},
		{"config", Config("x"), 2},
		{"auth", Auth("x"), 3},
		{"unreachable", Unreachable("x"), 4},
		{"not found", NotFound("x"), 5},
		{"unsupported", Unsupported("x"), 6},
		{"busy", Busy("x"), 7},
		{"plain", errors.New("x"), CodeFail},
		{"wrapped", errors.Join(Config("x")), 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Code(tc.err); got != tc.want {
				t.Fatalf("Code = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestScrubMasksRegisteredSecret(t *testing.T) {
	ResetSecrets()
	t.Cleanup(ResetSecrets)
	Register("hunter2-secret")

	got := Scrub("login failed for hunter2-secret at imap")
	if strings.Contains(got, "hunter2-secret") {
		t.Fatalf("secret leaked: %q", got)
	}
	if !strings.Contains(got, "login failed for") {
		t.Fatalf("masking ate the message: %q", got)
	}
}

func TestScrubLeavesShortValuesAlone(t *testing.T) {
	ResetSecrets()
	t.Cleanup(ResetSecrets)
	Register("ab")

	if got := Scrub("about ab"); got != "about ab" {
		t.Fatalf("short value must not be registered: %q", got)
	}
}

func TestScrubMasksURLUserinfo(t *testing.T) {
	got := Scrub("dial https://user:pa55@mail.example.com/EWS/Exchange.asmx failed")
	if strings.Contains(got, "pa55") || strings.Contains(got, "user:") {
		t.Fatalf("userinfo leaked: %q", got)
	}
	if !strings.Contains(got, "mail.example.com") {
		t.Fatalf("host lost: %q", got)
	}
}
