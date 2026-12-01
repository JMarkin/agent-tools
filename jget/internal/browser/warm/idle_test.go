package warm

import (
	"errors"
	"testing"
	"time"
)

func TestDeadlineAndRemaining(t *testing.T) {
	used := time.Unix(1000, 0)
	if got := Deadline(used, 0); !got.IsZero() {
		t.Fatalf("Deadline with idle 0 = %s, want zero", got)
	}
	if got := Deadline(used, time.Hour); !got.Equal(used.Add(time.Hour)) {
		t.Fatalf("Deadline = %s, want used+1h", got)
	}
	if _, ok := Remaining(used, used, 0); ok {
		t.Fatal("Remaining reported a deadline for idle 0")
	}
	left, ok := Remaining(used.Add(40*time.Minute), used, time.Hour)
	if !ok || left != 20*time.Minute {
		t.Fatalf("Remaining = %s (ok %v), want 20m", left, ok)
	}
	if Expired(used.Add(59*time.Minute), used, time.Hour) {
		t.Fatal("Expired fired before the deadline")
	}
	if !Expired(used.Add(61*time.Minute), used, time.Hour) {
		t.Fatal("Expired did not fire after the deadline")
	}
	if Expired(used.Add(1000*time.Hour), used, 0) {
		t.Fatal("Expired fired with the idle stop turned off")
	}
}

func TestNextWakeIsCapped(t *testing.T) {
	now := time.Unix(1000, 0)
	if got := NextWake(now, now.Add(5*time.Hour)); got != ReaperStep {
		t.Fatalf("NextWake far away = %s, want %s", got, ReaperStep)
	}
	if got := NextWake(now, now.Add(10*time.Second)); got != 10*time.Second {
		t.Fatalf("NextWake soon = %s, want 10s", got)
	}
	if got := NextWake(now, now.Add(-time.Minute)); got != 0 {
		t.Fatalf("NextWake past = %s, want 0", got)
	}
	if got := NextWake(now, time.Time{}); got != ReaperStep {
		t.Fatalf("NextWake with no deadline = %s, want %s", got, ReaperStep)
	}
}

func TestDecideTable(t *testing.T) {
	now := time.Unix(10000, 0)
	fresh := New(testIdentity(), 1234, now)
	old := New(testIdentity(), 1234, now.Add(-2*time.Hour))
	cases := []struct {
		name     string
		rec      Record
		loadErr  error
		idle     time.Duration
		lockFree bool
		want     Action
	}{
		{"no record", Record{}, errors.New("missing"), time.Hour, true, ActionExit},
		{"foreign version", func() Record { r := fresh; r.Version = 2; return r }(), nil, time.Hour, true, ActionJanitor},
		{"foreign name", func() Record { r := fresh; r.Name = "other"; return r }(), nil, time.Hour, true, ActionJanitor},
		{"idle off", old, nil, 0, true, ActionExit},
		{"still warm", fresh, nil, time.Hour, true, ActionSleep},
		{"expired but busy", old, nil, time.Hour, false, ActionSleep},
		{"expired and free", old, nil, time.Hour, true, ActionStop},
	}
	for _, tc := range cases {
		got, wait := Decide(now, tc.rec, tc.loadErr, tc.idle, tc.lockFree)
		if got != tc.want {
			t.Fatalf("%s: action = %v, want %v", tc.name, got, tc.want)
		}
		if got == ActionSleep && (wait <= 0 || wait > ReaperStep) {
			t.Fatalf("%s: sleep = %s, want (0, %s]", tc.name, wait, ReaperStep)
		}
	}
}
