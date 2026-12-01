package content

import "testing"

func TestRejected(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		ClassContent:   false,
		ClassThin:      true,
		ClassLoginWall: true,
		ClassErrorPage: true,
		ClassChallenge: true,
		"unknown":      false,
	}
	for class, want := range cases {
		if got := Rejected(class); got != want {
			t.Fatalf("Rejected(%q) = %v, want %v", class, got, want)
		}
	}
}
