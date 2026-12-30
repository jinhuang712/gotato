package window

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

// diffKind is what a row of a diff is.
type diffKind uint8

const (
	// diffSame is a line both sides have, and diffAdded and diffRemoved one that
	// one side alone has.
	diffSame diffKind = iota
	diffAdded
	diffRemoved
	// diffGap stands for the lines that are left out.
	diffGap
	// diffNote is no line of a file but words about the diff.
	diffNote
)

// diffRow is one row of a diff. The numbers of its line on the two sides count
// from 1, and are zero on a side without the line and where they are not known.
// state is that in which the coloring of the language comes to the line. hidden is how
// many lines a gap stands for, of which the numbers are the first, or 0 when not known.
type diffRow struct {
	kind          diffKind
	before, after int
	text          string
	state         uint64
	hidden        int
}

const (
	// diffContext is how many lines that both sides have stand beside a change.
	diffContext = 3
	// diffMaxBytes is the most a side may hold, diffMaxLines the most lines of
	// it, and diffMaxCells the most pairs of lines that are compared: what a diff
	// is made of in a moment, and a person reads.
	diffMaxBytes = 512 * 1024
	diffMaxLines = 1 << 14
	diffMaxCells = 1 << 20
)

var (
	errDiffBinary = errors.New("window: comparison needs UTF-8 text")
	errDiffLarge  = errors.New("window: file too large to compare")
)

// checkDiffText says why a text cannot be one side of a diff.
func checkDiffText(text string) error {
	if len(text) > diffMaxBytes {
		return errDiffLarge
	}
	if strings.IndexByte(text, 0) >= 0 || !utf8.ValidString(text) {
		return errDiffBinary
	}
	return nil
}

// lineDiff compares complete lines, keeping their endings until display.
func lineDiff(before, after string) ([]diffRow, error) {
	left, err := diffLines(before)
	if err != nil {
		return nil, err
	}
	right, err := diffLines(after)
	if err != nil {
		return nil, err
	}
	start := commonLines(left, right)
	if start == len(left) && start == len(right) {
		return nil, nil
	}
	endLeft, endRight := len(left), len(right)
	for endLeft > start && endRight > start && left[endLeft-1] == right[endRight-1] {
		endLeft--
		endRight--
	}
	removed, added := left[start:endLeft], right[start:endRight]
	// [LIVENESS] bound quadratic work after trimming the unchanged edges.
	if (len(removed)+1)*(len(added)+1) > diffMaxCells {
		return nil, errDiffLarge
	}
	first := max(0, start-diffContext)
	rows := appendContext(nil, left[first:start], first, first)
	rows = appendEdits(rows, removed, added, start)
	last := min(len(left), endLeft+diffContext)
	return appendContext(rows, left[endLeft:last], endLeft, endRight), nil
}

// diffLines are the lines of one side, each with its ending.
func diffLines(text string) ([]string, error) {
	if err := checkDiffText(text); err != nil {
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

// commonLines counts the lines that two lists start with alike.
func commonLines(a, b []string) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}

// diffLengths is a table whose cells count the longest common subsequence of the
// two suffixes. The extra row and column cover the empty suffix on either side.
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
func nextMatch(a, b []string, lengths []uint16, i, j int) (left, right int) {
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

// appendEdits adds the rows of two stretches that differ, which start after base
// lines on both sides.
func appendEdits(rows []diffRow, a, b []string, base int) []diffRow {
	lengths := diffLengths(a, b)
	for x, y := 0, 0; x < len(a) || y < len(b); {
		i, j := nextMatch(a, b, lengths, x, y)
		left, right := a[x:i], b[y:j]
		for n := range left {
			rows = append(rows, diffRow{kind: diffRemoved, before: base + x + n + 1, text: editText(left, right, n)})
		}
		for n := range right {
			rows = append(rows, diffRow{kind: diffAdded, after: base + y + n + 1, text: editText(right, left, n)})
		}
		same := commonLines(a[i:], b[j:])
		rows = appendContext(rows, a[i:i+same], base+i, base+j)
		x, y = i+same, j+same
	}
	return rows
}

// appendContext adds lines that both sides have, which start after so many lines
// on each, and leaves out what is far from a change.
func appendContext(rows []diffRow, lines []string, before, after int) []diffRow {
	for i, line := range lines {
		if i >= diffContext && i < len(lines)-diffContext {
			if i == diffContext {
				rows = append(rows, diffRow{kind: diffGap})
			}
			continue
		}
		text, _ := splitEnding(line)
		rows = append(rows, diffRow{kind: diffSame, before: before + i + 1, after: after + i + 1, text: text})
	}
	return rows
}

// splitEnding parts a line from what ends it.
func splitEnding(line string) (text, ending string) {
	text = strings.TrimSuffix(strings.TrimSuffix(line, "\r\n"), "\n")
	return text, line[len(text):]
}

// editText is the changed line i as its row shows it. It names the ending when
// the pair would look identical without it.
func editText(lines, other []string, i int) string {
	text, ending := splitEnding(lines[i])
	if i < len(other) {
		if beside, _ := splitEnding(other[i]); beside == text {
			return text + "  [" + endingName(ending) + "]"
		}
	}
	return text
}

// endingName names what ends a line.
func endingName(ending string) string {
	switch ending {
	case "\r\n":
		return "CRLF"
	case "\n":
		return "LF"
	default:
		return "no newline"
	}
}
