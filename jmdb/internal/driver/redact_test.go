package driver_test

import (
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
)

// TestRedact pins the two variants: *** on screen, nothing on disk.
func TestRedact(t *testing.T) {
	const withPassword = "postgresql://user:s3cret@host/shop"
	if got, want := driver.Redact(withPassword), "postgresql://user:***@host/shop"; got != want {
		t.Errorf("Redact() = %q, want %q", got, want)
	}
	if got, want := driver.WithoutPassword(withPassword), "postgresql://user@host/shop"; got != want {
		t.Errorf("WithoutPassword() = %q, want %q", got, want)
	}
	// A URL without a password has nothing to hide, and *** would be a lie.
	for _, fn := range []func(string) string{driver.Redact, driver.WithoutPassword} {
		if got := fn("sqlite:///tmp/app.db"); got != "sqlite:///tmp/app.db" {
			t.Errorf("sqlite url = %q, want it unchanged", got)
		}
		if got := fn("postgresql://user@host/shop"); got != "postgresql://user@host/shop" {
			t.Errorf("passwordless url = %q, want it unchanged", got)
		}
	}
}
