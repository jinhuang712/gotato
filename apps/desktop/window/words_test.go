package window

import (
	"testing"
	"time"
)

// A short path is written whole, and a long one by its last two names.
func TestBriefKeepsTheEndOfALongPath(t *testing.T) {
	for path, want := range map[string]string{
		"~/dev/projects/gotato": "~/dev/projects/gotato",
		"/var/folders/zs/hzg86f9d11j5xltb28qtt4pr0000gn/T/work/002": "…/work/002",
		"averyveryveryveryveryveryveryveryveryverylongsinglename":   "averyveryveryveryveryveryveryveryveryverylongsinglename",
	} {
		if got := brief(path); got != want {
			t.Errorf("brief(%q) = %q, want %q", path, got, want)
		}
	}
}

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
