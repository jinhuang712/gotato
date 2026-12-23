package window

import (
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// nextMinute is how long until the age counted from at changes, and false for
// one past an hour, which no timer follows.
func nextMinute(at, now time.Time) (time.Duration, bool) {
	d := now.Sub(at)
	return d.Truncate(time.Minute) + time.Minute - d, d < time.Hour
}

// nextAge is how long until the next age of a row under an hour changes,
// and false when no row shows one: an age in hours waits for the list to
// change.
func nextAge(sessions []contract.SessionInfo, now time.Time) (time.Duration, bool) {
	var wait time.Duration
	found := false
	for _, s := range sessions {
		if next, ok := nextMinute(s.UpdatedAt, now); ok && !s.Running && (!found || next < wait) {
			wait, found = next, true
		}
	}
	return wait, found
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
