package warm

import "time"

// ReaperStep bounds how often the reaper wakes, so an idle stop lands within the
// period plus one step.
const ReaperStep = 60 * time.Second

// Deadline is when the record goes idle; the zero time means "never".
func Deadline(used time.Time, idle time.Duration) time.Time {
	if idle <= 0 {
		return time.Time{}
	}
	return used.Add(idle)
}

// Remaining is the idle time left, and false when the machine never stops itself.
func Remaining(now, used time.Time, idle time.Duration) (time.Duration, bool) {
	deadline := Deadline(used, idle)
	if deadline.IsZero() {
		return 0, false
	}
	return deadline.Sub(now), true
}

// Expired reports whether the idle period has passed.
func Expired(now, used time.Time, idle time.Duration) bool {
	left, ok := Remaining(now, used, idle)
	return ok && left <= 0
}

// NextWake is how long the reaper sleeps before it looks again.
func NextWake(now, deadline time.Time) time.Duration {
	if deadline.IsZero() {
		return ReaperStep
	}
	left := deadline.Sub(now)
	if left < 0 {
		left = 0
	}
	return min(left, ReaperStep)
}

// Action is what the reaper does after one look at the record.
type Action int

// The reaper's one-step decisions, ordered by nothing in particular.
const (
	// ActionExit leaves the loop: no record, or the idle stop is off.
	ActionExit Action = iota
	// ActionJanitor removes a machine the running build cannot trust.
	ActionJanitor
	// ActionSleep waits, then looks again.
	ActionSleep
	// ActionStop removes the idle machine.
	ActionStop
)

// Decide is the reaper's whole brain: the record, the clock and whether the
// render lock is free give the next action. lockFree is only consulted once the
// idle period has passed, so a busy render always defers the stop.
func Decide(now time.Time, rec Record, loadErr error, idle time.Duration, lockFree bool) (Action, time.Duration) {
	if loadErr != nil {
		return ActionExit, 0
	}
	if rec.Version != RecordVersion || rec.Name != MachineName {
		return ActionJanitor, 0
	}
	left, ok := Remaining(now, rec.Used, idle)
	if !ok {
		return ActionExit, 0
	}
	if left > 0 {
		return ActionSleep, min(left, ReaperStep)
	}
	if !lockFree {
		return ActionSleep, ReaperStep
	}
	return ActionStop, 0
}
