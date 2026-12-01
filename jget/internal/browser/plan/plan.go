// Package plan holds the browser decisions that need no Chrome: which
// executable to drive, when a page counts as settled, and the time budget.
package plan

import "time"

// Defaults keep one render bounded so a stuck page cannot hang the caller.
const (
	DefaultTimeout = 20 * time.Second
	DefaultIdle    = 500 * time.Millisecond
)

// MaxIdleWindows caps the quiet wait, so a page that holds a connection open
// does not burn the whole timeout.
const MaxIdleWindows = 8

// Timeout resolves the render budget, falling back to DefaultTimeout.
func Timeout(d time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return DefaultTimeout
}

// Idle resolves the quiet window that counts as network idle.
func Idle(d time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return DefaultIdle
}

// Attach reports whether a DevTools endpoint replaces a local launch.
func Attach(cdpURL string) bool {
	return cdpURL != ""
}

// Quiet reports whether nothing moved for the idle window.
func Quiet(inflight int, last, now time.Time, idle time.Duration) bool {
	return inflight == 0 && now.Sub(last) >= idle
}

// PollStep is the interval between quiet checks while the page settles.
func PollStep(idle time.Duration) time.Duration {
	return min(max(idle/4, 5*time.Millisecond), 50*time.Millisecond)
}

// GiveUp is the longest quiet wait for one page.
func GiveUp(idle time.Duration) time.Duration {
	return idle * MaxIdleWindows
}
