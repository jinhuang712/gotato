package harness

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	cronFieldCount     = 5
	cronMinuteMax      = 59
	cronHourMax        = 23
	cronDOMMin         = 1
	cronDOMMax         = 31
	cronMonthMin       = 1
	cronMonthMax       = 12
	cronDOWMax         = 7
	cronLookaheadYears = 4
)

type cronFieldSpec struct {
	min        int
	max        int
	wrapSunday bool
}

// cronSchedule represents a parsed standard 5-field cron expression
// (minute, hour, day-of-month, month, day-of-week).
type cronSchedule struct {
	minute uint64
	hour   uint32
	dom    uint32
	month  uint16
	dow    uint8
	domAny bool
	dowAny bool
}

// parseCron parses a 5-field cron expression (minute hour dom month dow).
func parseCron(expr string) (cronSchedule, error) {
	fields := strings.Fields(expr)
	if len(fields) != cronFieldCount {
		return cronSchedule{}, fmt.Errorf("cron expression must have %d fields (minute hour dom month dow), got %d", cronFieldCount, len(fields))
	}
	minute, _, err := parseCronField(fields[0], cronFieldSpec{min: 0, max: cronMinuteMax})
	if err != nil {
		return cronSchedule{}, fmt.Errorf("cron minute: %w", err)
	}
	hour, _, err := parseCronField(fields[1], cronFieldSpec{min: 0, max: cronHourMax})
	if err != nil {
		return cronSchedule{}, fmt.Errorf("cron hour: %w", err)
	}
	dom, domAny, err := parseCronField(fields[2], cronFieldSpec{min: cronDOMMin, max: cronDOMMax})
	if err != nil {
		return cronSchedule{}, fmt.Errorf("cron day-of-month: %w", err)
	}
	month, _, err := parseCronField(fields[3], cronFieldSpec{min: cronMonthMin, max: cronMonthMax})
	if err != nil {
		return cronSchedule{}, fmt.Errorf("cron month: %w", err)
	}
	dow, dowAny, err := parseCronField(fields[4], cronFieldSpec{min: 0, max: cronDOWMax, wrapSunday: true})
	if err != nil {
		return cronSchedule{}, fmt.Errorf("cron day-of-week: %w", err)
	}
	return cronSchedule{
		minute: minute,
		hour:   uint32(hour),
		dom:    uint32(dom),
		month:  uint16(month),
		dow:    uint8(dow),
		domAny: domAny,
		dowAny: dowAny,
	}, nil
}

func parseCronField(field string, spec cronFieldSpec) (mask uint64, any bool, err error) {
	if field == "*" {
		any = true
	}
	for part := range strings.SplitSeq(field, ",") {
		bits, err := parseCronPart(part, spec)
		if err != nil {
			return 0, false, err
		}
		mask |= bits
	}
	if mask == 0 {
		return 0, false, fmt.Errorf("empty field %q", field)
	}
	return mask, any, nil
}

func parseCronPart(part string, spec cronFieldSpec) (uint64, error) {
	base, stepStr, hasStep := strings.Cut(part, "/")
	step := 1
	if hasStep {
		var err error
		step, err = strconv.Atoi(stepStr)
		if err != nil || step <= 0 {
			return 0, fmt.Errorf("invalid step %q", part)
		}
	}
	lo, hi, err := parseCronRange(base, spec, stepStr)
	if err != nil {
		return 0, err
	}
	var mask uint64
	for v := lo; v <= hi; v += step {
		bit := v
		if spec.wrapSunday && bit == cronDOWMax {
			bit = 0
		}
		mask |= 1 << uint(bit)
	}
	return mask, nil
}

func parseCronRange(base string, spec cronFieldSpec, stepStr string) (int, int, error) {
	if base == "*" {
		return spec.min, spec.max, nil
	}
	if loStr, hiStr, hasDash := strings.Cut(base, "-"); hasDash {
		lo, err := parseCronNum(loStr, spec.min, spec.max)
		if err != nil {
			return 0, 0, err
		}
		hi, err := parseCronNum(hiStr, spec.min, spec.max)
		if err != nil {
			return 0, 0, err
		}
		if lo > hi {
			return 0, 0, fmt.Errorf("range start %d exceeds end %d", lo, hi)
		}
		return lo, hi, nil
	}
	v, err := parseCronNum(base, spec.min, spec.max)
	if err != nil {
		return 0, 0, err
	}
	if stepStr != "" {
		return v, spec.max, nil
	}
	return v, v, nil
}

func parseCronNum(raw string, minVal, maxVal int) (int, error) {
	v, err := strconv.Atoi(raw)
	if err != nil || v < minVal || v > maxVal {
		return 0, fmt.Errorf("value %q out of range [%d,%d]", raw, minVal, maxVal)
	}
	return v, nil
}

// nextAfter returns the earliest minute strictly after t that c names, or false
// when none comes within cronLookaheadYears.
func (c cronSchedule) nextAfter(t time.Time) (next time.Time, ok bool) {
	// [LIVENESS] time only ever passes here: a date built for an hour that the clocks skip can lie before the one it was built from, and the search would never end.
	at := t.Add(time.Minute).Truncate(time.Minute)
	for limit := at.AddDate(cronLookaheadYears, 0, 0); at.Before(limit); {
		switch {
		case !c.matchHour(at):
			at = at.Add(time.Hour - time.Duration(at.Minute())*time.Minute)
		case c.minute&(1<<uint(at.Minute())) == 0:
			at = at.Add(time.Minute)
		default:
			return at, true
		}
	}
	return time.Time{}, false
}

// matchHour reports whether c names a minute of the hour that t is in.
func (c cronSchedule) matchHour(t time.Time) bool {
	return c.month&(1<<uint(t.Month())) != 0 && c.matchDay(t) && c.hour&(1<<uint(t.Hour())) != 0
}

func (c cronSchedule) matchDay(t time.Time) bool {
	domOK := c.dom&(1<<uint(t.Day())) != 0
	dowOK := c.dow&(1<<uint(t.Weekday())) != 0
	if c.domAny && c.dowAny {
		return true
	}
	if c.domAny {
		return dowOK
	}
	if c.dowAny {
		return domOK
	}
	return domOK || dowOK
}
