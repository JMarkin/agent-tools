package config

import "testing"

func TestParseSize(t *testing.T) {
	cases := []struct {
		raw  string
		want int64
	}{
		{"1MiB", 1 << 20},
		{"500KiB", 500 << 10},
		{"2mb", 2_000_000},
		{"1024", 1024},
		{"10B", 10},
	}
	for _, tc := range cases {
		got, err := ParseSize(tc.raw)
		if err != nil {
			t.Fatalf("%q: %v", tc.raw, err)
		}
		if got != tc.want {
			t.Errorf("%q = %d, want %d", tc.raw, got, tc.want)
		}
	}
	for _, raw := range []string{"", "lots", "5TiB"} {
		if _, err := ParseSize(raw); err == nil {
			t.Errorf("%q must not parse", raw)
		}
	}
}

func TestAccountDurationsAndLimits(t *testing.T) {
	account := &Account{}
	account.applyDefaults()
	if got := account.SyncIntervalDuration(); got.String() != "5m0s" {
		t.Fatalf("sync interval = %v", got)
	}
	if got := account.BusyTimeout(); got.String() != "10s" {
		t.Fatalf("busy timeout = %v", got)
	}
	limit, err := account.MaxCachedMIMEBytes()
	if err != nil || limit != 1<<20 {
		t.Fatalf("mime limit = %d (%v)", limit, err)
	}
	broken := &Account{SyncInterval: "nonsense", CacheBusyTimeout: "nonsense", MaxCachedMIME: "nonsense"}
	broken.applyDefaults()
	if broken.SyncIntervalDuration().String() != "5m0s" || broken.BusyTimeout().String() != "10s" {
		t.Fatal("a broken duration must fall back to the default")
	}
	if _, err := broken.MaxCachedMIMEBytes(); err == nil {
		t.Fatal("a broken size must be an error, never unlimited")
	}
	zero := &Account{MaxCachedMIME: "0"}
	if got, err := zero.MaxCachedMIMEBytes(); err != nil || got != 0 {
		t.Fatalf("an explicit zero must stay the no-limit value: %d (%v)", got, err)
	}
}
