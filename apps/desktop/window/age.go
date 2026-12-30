package window

import (
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Dates in the sidebar leave "now" after a minute and the clock at local
// midnight. Earlier days need no further wake-ups.
func nextDateChange(sessions []contract.SessionInfo, now time.Time, show sideDetail) (time.Duration, bool) {
	if show&(showCreated|showUpdated) == 0 {
		return 0, false
	}
	midnight := untilMidnight(now)
	start := now.Add(midnight).AddDate(0, 0, -1)
	var wait time.Duration
	check := func(at time.Time) {
		next := dateWait(at, start, now, midnight)
		if next == 0 {
			return
		}
		if wait == 0 || next < wait {
			wait = next
		}
	}
	for _, s := range sessions {
		if show&showUpdated != 0 {
			check(s.UpdatedAt)
		}
		if show&showCreated != 0 {
			check(s.CreatedAt)
		}
	}
	return wait, wait > 0
}

func dateWait(at, start, now time.Time, midnight time.Duration) time.Duration {
	if at.Before(start) {
		return 0
	}
	if age := now.Sub(at); age < time.Minute {
		return min(midnight, time.Minute-age)
	}
	return midnight
}

// createdOf is when a Session was made, or when it last changed when the
// Daemon did not say.
func createdOf(s contract.SessionInfo) time.Time {
	if s.CreatedAt.IsZero() {
		return s.UpdatedAt
	}
	return s.CreatedAt
}

// latest is the later of two times.
func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// untilAgeChange is the delay to the next whole minute of the running timer.
func untilAgeChange(d time.Duration) time.Duration { return time.Minute - max(0, d)%time.Minute }
