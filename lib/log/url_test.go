package log

import "testing"

func TestURLTarget(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"https://unregistered-user:unregistered-password@example.test:8443/private-path?access_token=unregistered-query#unregistered-fragment", "https://example.test:8443"},
		{"postgres://reader:unregistered-password@[::1]:5432/private-db?password=unregistered-query#unregistered-fragment", "postgres://[::1]:5432"},
		{"https://example.test", "https://example.test"},
		{"https://bad%host/private?token=unregistered-query", "[redacted target]"},
		{"file://localhost/private-path?token=unregistered-query", "[redacted target]"},
		{"sqlite:///private-path?token=unregistered-query", "[redacted target]"},
		{"sqlite://unregistered-local-file.db?token=unregistered-query", "[redacted target]"},
		{"/private-path?token=unregistered-query", "[redacted target]"},
		{"host=localhost password=unregistered-password", "[redacted target]"},
		{"postgres:unregistered-password", "[redacted target]"},
		{"", "[redacted target]"},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			if got := URLTarget(tc.raw); got != tc.want {
				t.Fatalf("URLTarget = %q, want %q", got, tc.want)
			}
		})
	}
}
