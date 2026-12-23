package window

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
)

// A short path is written whole, and a long one by its last two names.
func TestBriefKeepsTheEndOfALongPath(t *testing.T) {
	for path, want := range map[string]string{
		"~/dev/projects/gotato": "~/dev/projects/gotato",
		"/var/folders/zs/hzg86f9d11j5xltb28qtt4pr0000gn/T/work/002": "…/work/002",
		"/Users/sam/项目/客户资料/二零二六年/合同与发票/已签署":                        "/Users/sam/项目/客户资料/二零二六年/合同与发票/已签署",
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

// A text takes a capital by its first letter, of any alphabet, and nothing
// else in it changes.
func TestCapitalized(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "a": "A", "running": "Running", "Done": "Done", "élan vital": "Élan vital", "ßa": "ßa", "3 files": "3 files", "文件": "文件", " spaced": " spaced", "\xffraw": "\uFFFDraw",
	} {
		if got := capitalized(in); got != want {
			t.Errorf("capitalized(%q) = %q, want %q", in, got, want)
		}
	}
}

// A count in full has a comma between its thousands.
func TestGrouped(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 52927: "52,927", 1234567: "1,234,567"} {
		if got := grouped(n); got != want {
			t.Errorf("grouped(%d) = %q, want %q", n, got, want)
		}
	}
}

// The reason of a refusal is the Daemon's message, or the error's own text
// when it gave none, without the prefix of a Workspace and with a capital.
func TestReasonOf(t *testing.T) {
	for want, err := range map[string]error{
		"The name is taken":   &client.Error{Message: "workspaces: the name is taken"},
		"No such folder":      fmt.Errorf("client: %w", &client.Error{Message: "no such folder"}),
		"The daemon is gone":  errors.New("the daemon is gone"),
		"Élan is not a name":  errors.New("workspaces: élan is not a name"),
		"":                    errors.New("workspaces: "),
		"Says workspaces: so": errors.New("says workspaces: so"),
	} {
		if got := reasonOf(err); got != want {
			t.Errorf("reasonOf(%q) = %q, want %q", err, got, want)
		}
	}
}
