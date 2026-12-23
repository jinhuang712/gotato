package schedule

import (
	"fmt"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

const (
	// minDelay and maxDelay bound the duration of a schedule that comes once or
	// at an interval.
	minDelay = time.Second
	maxDelay = 30 * 24 * time.Hour
)

// Timing says when a schedule comes due. The zero Timing is no schedule.
type Timing struct {
	// Kind is one of contract.ScheduleKind…, and Expr what it reads.
	Kind, Expr string

	next func(last, now time.Time) (time.Time, bool)
}

// Parse reads the timing of a schedule. The refusal says to a model what is wrong
// with it.
func Parse(kind, expr string) (t Timing, refusal string) {
	t = Timing{Kind: kind, Expr: expr}
	switch kind {
	case contract.ScheduleKindOnce:
		delay, refusal := parseDelay("after", expr)
		t.next = func(last, now time.Time) (time.Time, bool) { return now.Add(delay), last.IsZero() }
		return t, refusal
	case contract.ScheduleKindInterval:
		every, refusal := parseDelay("every", expr)
		t.next = func(last, now time.Time) (time.Time, bool) { return nextInterval(every, last, now), true }
		return t, refusal
	case contract.ScheduleKindCron:
		fields, err := parseCron(expr)
		if err != nil {
			return Timing{}, err.Error()
		}
		t.next = func(_, now time.Time) (time.Time, bool) { return fields.nextAfter(now) }
		return t, ""
	default:
		return Timing{}, fmt.Sprintf("unknown kind of schedule %q", kind)
	}
}

// Next is when the schedule comes due after now, or false when it never does
// again. last is when it came due before, zero for the first time.
func (t Timing) Next(last, now time.Time) (next time.Time, ok bool) { return t.next(last, now) }

// parseDelay reads the duration given to the argument name of a spawn.
func parseDelay(name, raw string) (delay time.Duration, refusal string) {
	delay, err := time.ParseDuration(raw)
	if err != nil || delay < minDelay || delay > maxDelay {
		return 0, fmt.Sprintf("invalid %s duration %q (must be between %s and %s).", name, raw, minDelay, maxDelay)
	}
	return delay, ""
}

// nextInterval is the first time after now that is a whole number of every after
// last, so a late tick moves none of those that follow.
func nextInterval(every time.Duration, last, now time.Time) time.Time {
	if last.IsZero() {
		return now.Add(every)
	}
	late := max(0, now.Sub(last))
	return last.Add(late - late%every + every)
}
