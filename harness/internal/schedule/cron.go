package schedule

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	// cronSunday is the second number that names a Sunday, beside 0.
	cronSunday         = 7
	cronLookaheadYears = 4
)

// cronField is one field of a cron expression: the numbers it takes, and the
// mask of the schedule it fills.
type cronField struct {
	name     string
	min, max int
	mask     func(*cron) *cronMask
}

// cronFields are the fields of a cron expression in their order.
var cronFields = [...]cronField{
	{"minute", 0, 59, func(c *cron) *cronMask { return &c.minute }},
	{"hour", 0, 23, func(c *cron) *cronMask { return &c.hour }},
	{"day-of-month", 1, 31, func(c *cron) *cronMask { return &c.monthDay }},
	{"month", 1, 12, func(c *cron) *cronMask { return &c.month }},
	{"day-of-week", 0, cronSunday, func(c *cron) *cronMask { return &c.weekDay }},
}

// cronMask has a bit for each number that a field names. every says that the
// field is a "*", which leaves the choice of the day to the other day field.
type cronMask struct {
	bits  uint64
	every bool
}

// has reports whether the field names v.
func (m cronMask) has(v int) bool { return m.bits&(1<<uint(v)) != 0 }

// cron is a parsed cron expression.
type cron struct{ minute, hour, monthDay, month, weekDay cronMask }

// parseCron parses a cron expression of five fields: minute, hour, day of the
// month, month and day of the week.
func parseCron(expr string) (cron, error) {
	fields := strings.Fields(expr)
	if len(fields) != len(cronFields) {
		return cron{}, fmt.Errorf("cron expression must have %d fields (minute hour dom month dow), got %d", len(cronFields), len(fields))
	}
	var c cron
	for i, spec := range cronFields {
		mask, err := parseCronField(fields[i], spec)
		if err != nil {
			return cron{}, fmt.Errorf("cron %s: %w", spec.name, err)
		}
		*spec.mask(&c) = mask
	}
	if c.weekDay.has(cronSunday) {
		c.weekDay.bits |= 1 << uint(time.Sunday)
	}
	return c, nil
}

func parseCronField(field string, spec cronField) (cronMask, error) {
	mask := cronMask{every: field == "*"}
	for part := range strings.SplitSeq(field, ",") {
		bits, err := parseCronPart(part, spec)
		if err != nil {
			return cronMask{}, err
		}
		mask.bits |= bits
	}
	return mask, nil
}

func parseCronPart(part string, spec cronField) (bits uint64, err error) {
	base, stepText, stepped := strings.Cut(part, "/")
	step := 1
	if stepped {
		if step, err = strconv.Atoi(stepText); err != nil || step <= 0 {
			return 0, fmt.Errorf("invalid step %q", part)
		}
	}
	first, last, err := parseCronRange(base, spec)
	if err != nil {
		return 0, err
	}
	if stepped && !strings.Contains(base, "-") {
		last = spec.max
	}
	for v := first; v <= last; v += step {
		bits |= 1 << uint(v)
	}
	return bits, nil
}

// parseCronRange is the first and the last number that base names.
func parseCronRange(base string, spec cronField) (first, last int, err error) {
	if base == "*" {
		return spec.min, spec.max, nil
	}
	firstText, lastText, isRange := strings.Cut(base, "-")
	if first, err = parseCronNum(firstText, spec); err != nil || !isRange {
		return first, first, err
	}
	if last, err = parseCronNum(lastText, spec); err != nil {
		return 0, 0, err
	}
	if first > last {
		return 0, 0, fmt.Errorf("range start %d exceeds end %d", first, last)
	}
	return first, last, nil
}

func parseCronNum(raw string, spec cronField) (int, error) {
	v, err := strconv.Atoi(raw)
	if err != nil || v < spec.min || v > spec.max {
		return 0, fmt.Errorf("value %q out of range [%d,%d]", raw, spec.min, spec.max)
	}
	return v, nil
}

// nextAfter returns the earliest minute strictly after t that c names, or false
// when none comes within cronLookaheadYears.
func (c cron) nextAfter(t time.Time) (next time.Time, ok bool) {
	// [LIVENESS] time only ever passes here: a date built for an hour that the clocks skip can lie before the one it was built from, and the search would never end.
	at := t.Add(time.Minute).Truncate(time.Minute)
	for limit := at.AddDate(cronLookaheadYears, 0, 0); at.Before(limit); {
		switch {
		case !c.matchHour(at):
			at = at.Add(time.Hour - time.Duration(at.Minute())*time.Minute)
		case !c.minute.has(at.Minute()):
			at = at.Add(time.Minute)
		default:
			return at, true
		}
	}
	return time.Time{}, false
}

// matchHour reports whether c names a minute of the hour that t is in.
func (c cron) matchHour(t time.Time) bool {
	return c.month.has(int(t.Month())) && c.matchDay(t) && c.hour.has(t.Hour())
}

// matchDay reports whether c names the day of t. With both day fields given
// either may name it.
func (c cron) matchDay(t time.Time) bool {
	inMonth, inWeek := c.monthDay.has(t.Day()), c.weekDay.has(int(t.Weekday()))
	if c.monthDay.every || c.weekDay.every {
		return inMonth && inWeek
	}
	return inMonth || inWeek
}
