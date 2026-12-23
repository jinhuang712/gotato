package window

import (
	"testing"
	"time"
)

// inUTC is a clock that writes times in UTC.
var inUTC clock = func() time.Time { return time.Time{} }

// A time is written in seconds under a minute, in minutes and seconds under an
// hour, and from one hour on in hours and minutes. Under a second there is
// nothing to write.
func TestSeconds(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0:                               "",
		999 * time.Millisecond:          "",
		time.Second:                     "1s",
		59*time.Second + time.Second/2:  "59s",
		time.Minute:                     "1m 00s",
		125 * time.Second:               "2m 05s",
		59*time.Minute + 59*time.Second: "59m 59s",
		time.Hour:                       "1h 00m",
		3*time.Hour + 5*time.Minute + 59*time.Second: "3h 05m",
		23*time.Hour + 59*time.Minute:                "23h 59m",
		24 * time.Hour:                               "1d 00h",
		26 * time.Hour:                               "1d 02h",
		285*time.Hour + 27*time.Minute:               "11d 21h",
	} {
		if got := seconds(d); got != want {
			t.Errorf("seconds(%v) = %q, want %q", d, got, want)
		}
	}
}

// A task that took less than a second took "0s".
func TestTook(t *testing.T) {
	readsAs(t, "took", took, map[time.Duration]string{-time.Second: "0s", 0: "0s", 400 * time.Millisecond: "0s", 4 * time.Second: "4s", 3 * time.Hour: "3h 00m"})
}

// A time to an answer just under a step reads as the step, and never as 60.0s.
func TestLatencyAtItsEdges(t *testing.T) {
	readsAs(t, "latency", latency, map[time.Duration]string{
		0: "", 999 * time.Microsecond: "", time.Millisecond: "1 ms", 340 * time.Millisecond: "340 ms",
		999_600 * time.Microsecond: "1.0s", 1640 * time.Millisecond: "1.6s", 59_940 * time.Millisecond: "59.9s",
		59_960 * time.Millisecond: "1m 00s", 75 * time.Second: "1m 15s",
	})
	readsAs(t, "gapText", gapText, map[time.Duration]string{0: "<1s", 499 * time.Millisecond: "<1s", 500 * time.Millisecond: "1s", 59_500 * time.Millisecond: "1m 00s"})
	readsAs(t, "remaining", remaining, map[int]string{1: "<1m", 42: "42m", 60: "1h", 65: "1h 05m"})
}

// A message's time says as much of its day as the person needs.
func TestMoment(t *testing.T) {
	at := time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC)
	now := clock(func() time.Time { return at })
	for want, at := range map[string]time.Time{
		"10:05":               time.Date(2026, 12, 8, 10, 5, 0, 0, time.UTC),
		"Dec 7, 23:59":        time.Date(2026, 12, 7, 23, 59, 0, 0, time.UTC),
		"Dec 8, 2025, 10:05":  time.Date(2025, 12, 8, 10, 5, 0, 0, time.UTC),
		"01:30":               time.Date(2026, 12, 8, 3, 30, 0, 0, time.FixedZone("", 2*60*60)),
		"Dec 31, 2025, 23:00": time.Date(2026, 1, 1, 1, 0, 0, 0, time.FixedZone("", 2*60*60)),
	} {
		if got := now.moment(at); got != want {
			t.Errorf("moment(%v) = %q, want %q", at, got, want)
		}
	}
}

// The minutes of a range are one time when it starts and ends in one, and have
// their days when it goes over more than one.
func TestMinutesOfARange(t *testing.T) {
	from := time.Date(2026, 12, 14, 9, 12, 5, 0, time.UTC)
	for long, want := range map[time.Duration]string{0: "09:12", 30 * time.Second: "09:12", 4 * time.Minute: "09:12 – 09:16", day: "Dec 14, 09:12 – Dec 15, 09:12"} {
		if got := inUTC.minutes(timeRange{from, from.Add(long)}); got != want {
			t.Errorf("a range of %v reads %q, want %q", long, got, want)
		}
	}
}
