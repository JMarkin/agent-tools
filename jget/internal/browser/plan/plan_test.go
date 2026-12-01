package plan

import (
	"testing"
	"time"
)

func TestTimeout(t *testing.T) {
	t.Parallel()
	if got := Timeout(0); got != DefaultTimeout {
		t.Fatalf("Timeout(0) = %v, want %v", got, DefaultTimeout)
	}
	if got := Timeout(2 * time.Second); got != 2*time.Second {
		t.Fatalf("Timeout(2s) = %v, want 2s", got)
	}
}

func TestIdle(t *testing.T) {
	t.Parallel()
	if got := Idle(0); got != DefaultIdle {
		t.Fatalf("Idle(0) = %v, want %v", got, DefaultIdle)
	}
	if got := Idle(time.Second); got != time.Second {
		t.Fatalf("Idle(1s) = %v, want 1s", got)
	}
}

func TestAttach(t *testing.T) {
	t.Parallel()
	if !Attach("http://127.0.0.1:9222") {
		t.Fatal("a CDP URL must attach instead of launching")
	}
	if Attach("") {
		t.Fatal("no CDP URL must launch a local executable")
	}
}

func TestQuiet(t *testing.T) {
	t.Parallel()
	now := time.Now()
	if !Quiet(0, now.Add(-time.Second), now, 100*time.Millisecond) {
		t.Fatal("no request in flight and the window passed")
	}
	if Quiet(1, now.Add(-time.Second), now, 100*time.Millisecond) {
		t.Fatal("quiet while a request is in flight")
	}
	if Quiet(0, now, now, 100*time.Millisecond) {
		t.Fatal("the quiet window was skipped")
	}
}

func TestPollStep(t *testing.T) {
	t.Parallel()
	cases := []struct {
		idle time.Duration
		want time.Duration
	}{
		{time.Millisecond, 5 * time.Millisecond},
		{200 * time.Millisecond, 50 * time.Millisecond},
		{DefaultIdle, 50 * time.Millisecond},
	}
	for _, tc := range cases {
		if got := PollStep(tc.idle); got != tc.want {
			t.Fatalf("PollStep(%v) = %v, want %v", tc.idle, got, tc.want)
		}
	}
}

func TestGiveUp(t *testing.T) {
	t.Parallel()
	if got := GiveUp(DefaultIdle); got != DefaultIdle*MaxIdleWindows {
		t.Fatalf("GiveUp() = %v, want %v", got, DefaultIdle*MaxIdleWindows)
	}
}
