package errs

import (
	"errors"
	"fmt"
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
