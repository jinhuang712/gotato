package window

import (
	"slices"
	"strings"
)

type diffKind uint8

const (
	diffSame diffKind = iota
	diffAdded
	diffRemoved
	diffGap
)

// A line number is one-based, or zero on the side without that line.
type diffRow struct {
	kind     diffKind
	old, new int
	text     string
}

const (
	diffContext  = 3
	diffMaxLines = 1 << 14
	diffMaxCells = 1 << 20
)

// lineDiff compares complete lines, keeping their endings until display.
func lineDiff(before, after string) ([]diffRow, error) {
	old, err := diffLines(before)
	if err != nil {
		return nil, err
	}
	new, err := diffLines(after)
	if err != nil {
		return nil, err
	}
	start := commonLines(old, new)
	if start == len(old) && start == len(new) {
		return nil, nil
	}
	endOld, endNew := len(old), len(new)
	for endOld > start && endNew > start && old[endOld-1] == new[endNew-1] {
		endOld--
		endNew--
	}
	left, right := old[start:endOld], new[start:endNew]
	// [LIVENESS] bound quadratic work after trimming the unchanged edges.
	if (len(left)+1)*(len(right)+1) > diffMaxCells {
		return nil, errDiffLarge
	}
	first := max(0, start-diffContext)
	rows := appendContext(nil, old[first:start], first, first)
	rows = appendEdits(rows, left, right, start)
	last := min(len(old), endOld+diffContext)
	return appendContext(rows, old[endOld:last], endOld, endNew), nil
}

func diffLines(text string) ([]string, error) {
	if err := validateDiffText(text); err != nil {
		return nil, err
	}
	var lines []string
	for line := range strings.Lines(text) {
		// [LIVENESS] a small file of blank lines can still make too many rows.
		if len(lines) == diffMaxLines {
			return nil, errDiffLarge
		}
		lines = append(lines, line)
	}
	return lines, nil
}

func commonLines(a, b []string) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}

// Each cell counts the longest common subsequence of the two suffixes.
// The extra row and column cover the empty suffix on either side.
func diffLengths(a, b []string) []uint16 {
	width := len(b) + 1
	lengths := make([]uint16, (len(a)+1)*width)
	for i, left := range slices.Backward(a) {
		for j, right := range slices.Backward(b) {
			k := i*width + j
			if left == right {
				lengths[k] = lengths[k+width+1] + 1
			} else {
				lengths[k] = max(lengths[k+width], lengths[k+1])
			}
		}
	}
	return lengths
}

// nextMatch walks the table to the next unchanged line, or both ends.
func nextMatch(a, b []string, lengths []uint16, i, j int) (int, int) {
	width := len(b) + 1
	for i < len(a) && j < len(b) {
		if a[i] == b[j] {
			return i, j
		}
		k := i*width + j
		if lengths[k+width] >= lengths[k+1] {
			i++
		} else {
			j++
		}
	}
	return len(a), len(b)
}

func appendEdits(rows []diffRow, a, b []string, base int) []diffRow {
	lengths := diffLengths(a, b)
	for x, y := 0, 0; x < len(a) || y < len(b); {
		i, j := nextMatch(a, b, lengths, x, y)
		left, right := a[x:i], b[y:j]
		for n := range left {
			rows = append(rows, diffRow{diffRemoved, base + x + n + 1, 0, editText(left, right, n)})
		}
		for n := range right {
			rows = append(rows, diffRow{diffAdded, 0, base + y + n + 1, editText(right, left, n)})
		}
		same := commonLines(a[i:], b[j:])
		rows = appendContext(rows, a[i:i+same], base+i, base+j)
		x, y = i+same, j+same
	}
	return rows
}

func appendContext(rows []diffRow, lines []string, old, new int) []diffRow {
	for i, line := range lines {
		if i >= diffContext && i < len(lines)-diffContext {
			if i == diffContext {
				rows = append(rows, diffRow{kind: diffGap})
			}
			continue
		}
		rows = append(rows, diffRow{diffSame, old + i + 1, new + i + 1, diffLineText(line)})
	}
	return rows
}

func diffLineText(line string) string {
	return strings.TrimSuffix(strings.TrimSuffix(line, "\r\n"), "\n")
}

// Expose a change of line ending when the pair would look identical.
func editText(lines, other []string, i int) string {
	text := diffLineText(lines[i])
	if i >= len(other) || text != diffLineText(other[i]) {
		return text
	}
	switch lines[i][len(text):] {
	case "\r\n":
		return text + "  [CRLF]"
	case "\n":
		return text + "  [LF]"
	default:
		return text + "  [no newline]"
	}
}
