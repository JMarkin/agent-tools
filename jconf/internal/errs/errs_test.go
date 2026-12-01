package errs

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestCodeOf(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want Code
	}{
		{"nil", nil, OK},
		{"typed", New(NotFound, "gone"), NotFound},
		{"wrapped typed", fmt.Errorf("outer: %w", New(Busy, "locked")), Busy},
		{"plain", errors.New("boom"), Failure},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CodeOf(tc.err); got != tc.want {
				t.Fatalf("CodeOf = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestDocumentedCodeTable(t *testing.T) {
	// Numbers are append-only; agents branch on them, so the table is part of the contract.
	table := []struct {
		name string
		code Code
		want int
	}{
		{"OK", OK, 0},
		{"Failure", Failure, 1},
		{"Usage", Usage, 2},
		{"Config", Config, 3},
		{"NotFound", NotFound, 4},
		{"Upstream", Upstream, 13},
		{"Busy", Busy, 6},
		{"Auth", Auth, 5},
		{"Conflict", Conflict, 7},
	}
	for _, tc := range table {
		t.Run(tc.name, func(t *testing.T) {
			if int(tc.code) != tc.want {
				t.Fatalf("%s = %d, want %d", tc.name, tc.code, tc.want)
			}
		})
	}
}

func TestRenderKeepsOneLine(t *testing.T) {
	err := Wrap(Upstream, errors.New("dial tcp"), "fetch %s", "https://example.com").
		WithHint("check the network")
	got := Render(err)
	if strings.Contains(got, "\n") {
		t.Fatalf("stderr must stay one line: %q", got)
	}
	for _, want := range []string{"fetch https://example.com", "dial tcp", "hint: check the network"} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q missing in %q", want, got)
		}
	}
}
