package sandbox

import (
	"slices"
	"strings"
)

const (
	// maxDiffDistance is the most changed lines that lineCounts counts one by
	// one.
	maxDiffDistance = 8000
	// maxDiffSteps bounds the work of a count, a tenth of a second or so: what
	// maxDiffDistance takes when no line is found again, and as much for the
	// lines that are.
	maxDiffSteps = maxDiffDistance * maxDiffDistance
)

// lineCounts returns how many lines a line diff from old to updated adds and
// removes.
func lineCounts(old, updated string) (added, removed int) {
	a, b := splitLines(old), splitLines(updated)
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	d, ok := editDistance(a, b)
	// [LIMITATION] past the bounds a diff costs too much, so every line from the first change to the last counts as removed and added.
	if !ok {
		return len(b), len(a)
	}
	added = (d + len(b) - len(a)) / 2
	return added, d - added
}

// splitLines splits s into lines, each with its line end.
func splitLines(s string) []string { return slices.Collect(strings.Lines(s)) }

// mostOf reports whether part is more than half of whole: a file of which most
// lines change is sent sooner with write, and one of which most stay with edit.
func mostOf(part, whole int) bool { return 2*part > whole }

// editDistance is the fewest lines to add and remove to turn a into b, by
// Myers' greedy algorithm, and false when it is past the bounds.
func editDistance(a, b []string) (int, bool) {
	most := min(len(a)+len(b), maxDiffDistance)
	v := make([]int, 2*most+2)
	steps := 0
	for d := 0; d <= most; d++ {
		for k := -d; k <= d; k += 2 {
			from := furthest(v, most, k, d)
			x := slide(a, b, from, from-k)
			v[most+k] = x
			if x >= len(a) && x-k >= len(b) {
				return d, true
			}
			steps += 1 + x - from
		}
		// [LIVENESS] the work grows with the square of the lines that differ, and no call can be canceled in it.
		if steps > maxDiffSteps {
			return 0, false
		}
	}
	return 0, false
}

// furthest is where diagonal k starts on step d: one step down from diagonal
// k+1 or one step right from diagonal k-1, whichever reaches further. v is
// indexed from off.
func furthest(v []int, off, k, d int) int {
	if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
		return v[off+k+1]
	}
	return v[off+k-1] + 1
}

// slide follows equal lines from a[x] and b[y] and returns the x it ends at.
func slide(a, b []string, x, y int) int {
	for x < len(a) && y < len(b) && a[x] == b[y] {
		x++
		y++
	}
	return x
}
