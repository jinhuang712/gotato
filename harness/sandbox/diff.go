package sandbox

import (
	"slices"
	"strings"
)

// maxDiffLines is the most lines on either side that lineCounts diffs.
const maxDiffLines = 20000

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
	// [LIMITATION] past the cap a diff costs too much, so every old line counts as removed and every new line as added.
	if len(a) > maxDiffLines || len(b) > maxDiffLines {
		return len(b), len(a)
	}
	d := editDistance(a, b)
	added = (d + len(b) - len(a)) / 2
	return added, d - added
}

// splitLines splits s into lines, each with its line end.
func splitLines(s string) []string { return slices.Collect(strings.Lines(s)) }

// mostOf reports whether part is more than half of whole: a file of which most
// lines change is sent sooner with write, and one of which most stay with edit.
func mostOf(part, whole int) bool { return 2*part > whole }

// editDistance is the fewest lines to add and remove to turn a into b, by
// Myers' greedy algorithm.
func editDistance(a, b []string) int {
	most := len(a) + len(b)
	v := make([]int, 2*most+2)
	for d := 0; d <= most; d++ {
		for k := -d; k <= d; k += 2 {
			x := furthest(v, most, k, d)
			x = slide(a, b, x, x-k)
			v[most+k] = x
			if x >= len(a) && x-k >= len(b) {
				return d
			}
		}
	}
	return most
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
