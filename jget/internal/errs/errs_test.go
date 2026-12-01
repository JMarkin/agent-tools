package errs

import "testing"

func TestEveryCodeIsDistinct(t *testing.T) {
	t.Parallel()
	codes := []Code{OK, Failure, Usage, Network, Blocked, Unreadable, CacheMiss}
	seen := make(map[Code]bool, len(codes))
	for _, c := range codes {
		if seen[c] {
			t.Fatalf("duplicate code %d", c)
		}
		seen[c] = true
		if int(c) < 0 || int(c) > 6 {
			t.Fatalf("code %d outside the documented range 0..6", c)
		}
	}
}
