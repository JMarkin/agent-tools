package config

import (
	"path/filepath"
	"testing"
)

// TestDirsHonourXdg covers the override and the HOME fallback of every helper.
func TestDirsHonourXdg(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	t.Setenv("HOME", home)
	cases := []struct {
		env  string
		set  string
		fn   func() string
		want string
	}{
		{"XDG_DATA_HOME", filepath.Join("x", "data"), DataDir, filepath.Join("x", "data")},
		{"XDG_DATA_HOME", "", DataDir, filepath.Join(home, ".local", "share")},
		{"XDG_STATE_HOME", filepath.Join("x", "state"), StateDir, filepath.Join("x", "state")},
		{"XDG_STATE_HOME", "", StateDir, filepath.Join(home, ".local", "state")},
		{"XDG_CACHE_HOME", filepath.Join("x", "cache"), CacheDir, filepath.Join("x", "cache")},
		{"XDG_CACHE_HOME", "", CacheDir, filepath.Join(home, ".cache")},
	}
	for _, tc := range cases {
		t.Setenv(tc.env, tc.set)
		if got := tc.fn(); got != tc.want {
			t.Errorf("%s=%q: got %q, want %q", tc.env, tc.set, got, tc.want)
		}
	}
	if got := Home(); got != home {
		t.Errorf("Home() = %q, want %q", got, home)
	}
}
