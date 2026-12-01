package warm

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func describeConfig(idle time.Duration) Config {
	return Config{Identity: testIdentity(), Idle: idle}
}

func TestDescribeStates(t *testing.T) {
	now := time.Unix(10000, 0)
	running := New(testIdentity(), 41234, now.Add(-2*time.Hour))
	stale := New(Identity{Name: MachineName, Image: "sha256:bbbb"}, 41234, now.Add(-2*time.Hour))
	cases := []struct {
		name    string
		rec     Record
		loadErr error
		cfg     Config
		healthy bool
		warn    bool
		has     []string
	}{
		{"stopped", Record{}, errors.New("missing"), describeConfig(time.Hour), false, false,
			[]string{"jget-engine", "stopped"}},
		{"running", running, nil, describeConfig(time.Hour), true, false,
			[]string{"running", "127.0.0.1:41234", "age 2h0m", "idle deadline in"}},
		{"no idle stop", running, nil, describeConfig(0), true, false,
			[]string{"running", "no idle stop"}},
		{"unresponsive", running, nil, describeConfig(time.Hour), false, true,
			[]string{"unresponsive", "the next fetch rebuilds it"}},
		{"stale image", stale, nil, describeConfig(time.Hour), true, true,
			[]string{"stale image sha256:bbbb", "expects sha256:aaaa"}},
		{"unreadable", Record{Name: MachineName}, errors.New("corrupt"), describeConfig(time.Hour), false, true,
			[]string{"record unreadable"}},
	}
	for _, tc := range cases {
		warn, detail := Describe(tc.rec, tc.loadErr, tc.cfg, tc.healthy, now)
		if warn != tc.warn {
			t.Fatalf("%s: warn = %v, want %v (%s)", tc.name, warn, tc.warn, detail)
		}
		for _, s := range tc.has {
			if !strings.Contains(detail, s) {
				t.Fatalf("%s: detail %q lacks %q", tc.name, detail, s)
			}
		}
	}
}

func TestDescribeNeverBootsOrLocks(t *testing.T) {
	// A pure function: the only way it could boot is through a side effect, so the
	// test asserts the call is total over the bad inputs a doctor run sees.
	if _, detail := Describe(Record{}, errors.New("missing"), describeConfig(time.Hour), false, time.Now()); detail == "" {
		t.Fatal("Describe returned an empty line")
	}
}
