package errs

import (
	"testing"

	liberrs "git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

func TestEveryCodeIsDistinct(t *testing.T) {
	t.Parallel()
	codes := []Code{OK, Failure, Usage, Network, Blocked, Unreadable, CacheMiss}
	seen := make(map[Code]bool, len(codes))
	for _, c := range codes {
		if seen[c] {
			t.Fatalf("duplicate code %d", c)
		}
		seen[c] = true
		if int(c) < 0 || int(c) > int(liberrs.Unsupported) {
			t.Fatalf("code %d outside the canonical table", c)
		}
	}
}
