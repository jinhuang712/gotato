package sandbox

import (
	"strings"
	"testing"
)

// lineCounts counts a line diff, and gives up past the line cap.
func TestLineCounts(t *testing.T) {
	cases := []struct {
		old, new       string
		added, removed int
	}{
		{"", "", 0, 0},
		{"", "a\nb\n", 2, 0},
		{"a\nb\n", "", 0, 2},
		{"a\nb\nc\n", "a\nx\nc\n", 1, 1},
		{"a\nb\nc\n", "c\nb\na\n", 2, 2},
		{"a\nb\n", "a\nb\nc\n", 1, 0},
	}
	for _, c := range cases {
		added, removed := lineCounts(c.old, c.new)
		if added != c.added || removed != c.removed {
			t.Errorf("lineCounts(%q, %q) = +%d -%d, want +%d -%d", c.old, c.new, added, removed, c.added, c.removed)
		}
	}
	big := numbered(maxDiffLines + 1)
	if added, removed := lineCounts(big, "x\n"+big); added != 1 || removed != 0 {
		t.Errorf("common lines are not trimmed: +%d -%d", added, removed)
	}
	added, removed := lineCounts(big, strings.ReplaceAll(big, "line", "row"))
	if added != maxDiffLines+1 || removed != maxDiffLines+1 {
		t.Errorf("past the cap = +%d -%d", added, removed)
	}
}
