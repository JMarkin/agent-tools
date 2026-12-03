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
		{"config", Config("x"), 3},
		{"auth", Auth("x"), 5},
		{"unreachable", Unreachable("x"), 13},
		{"not found", NotFound("x"), 4},
		{"unsupported", Unsupported("x"), 14},
		{"busy", Busy("x"), 6},
		{"plain", errors.New("x"), CodeFail},
		{"wrapped", errors.Join(Config("x")), 3},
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

// TestScrubPinsTheMaskBytes ratifies the masking jmmail shipped before the rules
// moved to lib/errs: agents match the eight-asterisk mask and the ***@ replacement.
func TestScrubPinsTheMaskBytes(t *testing.T) {
	ResetSecrets()
	t.Cleanup(ResetSecrets)
	Register("hunter2-secret")

	cases := []struct{ name, in, want string }{
		{"token", "auth failed for hunter2-secret", "auth failed for ********"},
		{"userinfo", "https://user:hunter2-secret@imap.example.com/INBOX",
			"https://***@imap.example.com/INBOX"},
		{"both", "hunter2-secret at https://u:p@imap.example.com", "******** at https://***@imap.example.com"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Scrub(tc.in); got != tc.want {
				t.Fatalf("Scrub() = %q, want %q", got, tc.want)
			}
		})
	}
}
