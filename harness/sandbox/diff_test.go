package sandbox

import (
	"strings"
	"testing"
)

// lineCounts counts a line diff, and gives up past the bound.
func TestLineCounts(t *testing.T) {
	t.Parallel()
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
	big := numbered(1_000_000)
	if added, removed := lineCounts(big, "x\n"+big); added != 1 || removed != 0 {
		t.Errorf("common lines are not trimmed: +%d -%d", added, removed)
	}
	if added, removed := lineCounts(big, "x\n"+strings.Replace(big, "line 500000\n", "", 1)+"y\n"); added != 2 || removed != 1 {
		t.Errorf("three changes far apart in a long file = +%d -%d, want +2 -1", added, removed)
	}
	replaced := numbered(maxDiffDistance)
	added, removed := lineCounts(replaced, strings.ReplaceAll(replaced, "line", "row"))
	if added != maxDiffDistance || removed != maxDiffDistance {
		t.Errorf("past the bound = +%d -%d", added, removed)
	}
}

// The work of a count is bounded, also where many lines are the same.
func BenchmarkLineCountsAtTheBound(b *testing.B) {
	for name, texts := range map[string][2]string{
		"all differ": {numbered(20_000), strings.ReplaceAll(numbered(20_000), "line", "row")},
		"one line":   {"x\n" + strings.Repeat("\n", 1_000_000) + "x\n", "y\n" + strings.Repeat("\n", 990_000) + "y\n"},
	} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				lineCounts(texts[0], texts[1])
			}
		})
	}
}
