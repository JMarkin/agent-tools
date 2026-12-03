package errs

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestCodeOf(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		err  error
		want Code
	}{
		{"nil", nil, OK},
		{"failure", New(Failure, "boom"), Failure},
		{"wrapped chain", fmt.Errorf("outer: %w", New(Failure, "guard")), Failure},
		{"plain error", errors.New("plain"), Failure},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := CodeOf(tc.err); got != tc.want {
				t.Fatalf("CodeOf(%v) = %d, want %d", tc.err, got, tc.want)
			}
		})
	}
}

func TestScrubMasksRegisteredValue(t *testing.T) {
	ResetSecrets()
	t.Cleanup(ResetSecrets)
	Register("hunter2-secret")

	got := Scrub("GET failed for hunter2-secret on the instance")
	if strings.Contains(got, "hunter2-secret") {
		t.Fatalf("secret leaked: %q", got)
	}
	if want := "GET failed for ******** on the instance"; got != want {
		t.Fatalf("Scrub() = %q, want %q", got, want)
	}
}

func TestScrubKeepsHostForURLUserinfo(t *testing.T) {
	ResetSecrets()
	t.Cleanup(ResetSecrets)

	got := Scrub("dial https://user:pa55@wiki.example.com/rest/api failed")
	if want := "dial https://***@wiki.example.com/rest/api failed"; got != want {
		t.Fatalf("Scrub() = %q, want %q", got, want)
	}
}

func TestScrubIgnoresShortAndEmptyValues(t *testing.T) {
	ResetSecrets()
	t.Cleanup(ResetSecrets)
	Register("ab")
	Register("")

	if got, want := Scrub("about ab"), "about ab"; got != want {
		t.Fatalf("Scrub() = %q, want %q", got, want)
	}
}

func TestResetSecretsDropsTheRegistry(t *testing.T) {
	ResetSecrets()
	t.Cleanup(ResetSecrets)
	Register("hunter2-secret")
	ResetSecrets()

	if got, want := Scrub("hunter2-secret"), "hunter2-secret"; got != want {
		t.Fatalf("stale registry still masked: %q", got)
	}
}

func TestScrubMasksUserinfoWithoutRegistry(t *testing.T) {
	ResetSecrets()
	t.Cleanup(ResetSecrets)

	if got, want := Scrub("https://admin:s3cret@wiki.example.com/x"), "https://***@wiki.example.com/x"; got != want {
		t.Fatalf("Scrub() = %q, want %q", got, want)
	}
}

func TestErrorRendering(t *testing.T) {
	t.Parallel()
	base := New(Failure, "dial failed")
	if got, want := base.Error(), "dial failed"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	hinted := base.WithHint("check the proxy")
	if got, want := hinted.Error(), "dial failed\n  hint: check the proxy"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	cause := errors.New("i/o timeout")
	wrapped := Wrap(Failure, cause, "GET %s", "https://example.com")
	if !errors.Is(wrapped, cause) {
		t.Fatal("wrapped error does not expose its cause")
	}
	if got, want := wrapped.Error(), "GET https://example.com: i/o timeout"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	wrapped.Inline = true
	wrapped.WithHint("retry once")
	if got, want := wrapped.Error(), "GET https://example.com: i/o timeout (hint: retry once)"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
}
