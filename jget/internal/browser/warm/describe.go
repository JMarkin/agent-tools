package warm

import (
	"fmt"
	"time"
)

// Config is what the status line needs beyond the record itself.
type Config struct {
	Identity
	Idle time.Duration
}

// Describe renders one line for `jget doctor` and `jget engine status` without
// booting, locking or touching the machine. warn reports a state the operator
// should look at.
func Describe(rec Record, loadErr error, cfg Config, healthy bool, now time.Time) (warn bool, detail string) {
	switch {
	case loadErr != nil && rec.Name == "":
		return false, MachineName + " stopped"
	case loadErr != nil:
		return true, MachineName + " record unreadable, the next fetch rebuilds it"
	case Usable(rec, cfg.Identity) != nil:
		return true, fmt.Sprintf("%s stale image %s (this build expects %s)", rec.Name, rec.Image, cfg.Image)
	case !healthy:
		return true, fmt.Sprintf("%s unresponsive 127.0.0.1:%d, the next fetch rebuilds it", rec.Name, rec.Port)
	}
	age := round(now.Sub(rec.Created))
	if cfg.Idle <= 0 {
		return false, fmt.Sprintf("%s running 127.0.0.1:%d age %s no idle stop", rec.Name, rec.Port, age)
	}
	left, _ := Remaining(now, rec.Used, cfg.Idle)
	return false, fmt.Sprintf("%s running 127.0.0.1:%d age %s idle deadline in %s",
		rec.Name, rec.Port, age, round(left))
}

// round trims a duration to the largest useful unit, so a status line stays short.
func round(d time.Duration) time.Duration {
	switch {
	case d < 0:
		return 0
	case d < time.Minute:
		return d.Round(time.Second)
	case d < time.Hour:
		return d.Round(time.Minute)
	default:
		return d.Round(time.Minute)
	}
}
