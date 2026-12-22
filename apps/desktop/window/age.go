package window

import (
	"fmt"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The lengths an age is counted in.
const (
	day  = 24 * time.Hour
	week = 7 * day
)

// age writes how long ago something happened in a few characters: now, 12m,
// 2h, 3d, 5w.
func age(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < day:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	case d < week:
		return fmt.Sprintf("%dd", int(d/day))
	default:
		return fmt.Sprintf("%dw", int(d/week))
	}
}

// nextMinute is how long until the age counted from at changes, and false for
// one past an hour, which no timer follows.
func nextMinute(at, now time.Time) (time.Duration, bool) {
	d := now.Sub(at)
	return (d/time.Minute+1)*time.Minute - d, d < time.Hour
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
