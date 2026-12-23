package sandbox

import (
	"bytes"
	"fmt"
	"unicode/utf8"
)

// savedPreviewBytes is how much a cut output keeps of each end when all of it
// was saved, since the model searches the file.
const savedPreviewBytes = 2 << 10

// lines counts the lines of a text of size bytes with breaks line ends,
// the last ending in last.
func lines(size, breaks int, last byte) int {
	if size > 0 && last != '\n' {
		return breaks + 1
	}
	return breaks
}

// settle returns the output for the result, once: all of it within the caps, or
// its first and its last lines around a line that says which lines were left
// out, how to read just those, and names the file it saved the output to.
func (o *output) settle() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	total := lines(o.total, o.breaks, o.last)
	if o.total <= maxOutputBytes && total <= maxResultLines {
		return string(o.all)
	}
	saved, err := o.save()
	complete := err == nil && !o.capped
	// [DATA-LOSS] keep the larger preview if the file could not retain all the output.
	size := outputPartBytes
	if complete {
		size = savedPreviewBytes
	}
	first, last, whole := o.preview(size)
	from := bytes.Count(first, []byte("\n")) + 1
	to := total - lines(len(last), bytes.Count(last, []byte("\n")), o.last)
	if !whole {
		to++
	}
	// How to read just the lines left out, when the cut falls between lines.
	how := ""
	if complete && whole && bytes.HasSuffix(first, []byte("\n")) {
		how = o.readOn(from, to)
	}
	note := fmt.Sprintf("[Output cut here: lines %d to %d of %d, %d of %d bytes.%s %s]\n", from, to, total, o.total-len(first)-len(last), o.total, how, o.kept(saved, err))
	if !bytes.HasSuffix(first, []byte("\n")) {
		note = "\n" + note
	}
	return string(first) + note + string(last)
}

// readHint says how the lines from and to of a saved output, and those between,
// are read.
type readHint func(from, to int) string

func readWithRead(from, to int) string {
	return fmt.Sprintf(" Read them with read, offset=%d and limit=%d.", from, to-from+1)
}

// readWithBash is for an output that is saved where only commands reach it.
func readWithBash(from, to int) string {
	return fmt.Sprintf(" Read them with bash, for example: sed -n '%d,%dp' on that file.", from, to)
}

// kept says how much of the output the file at saved holds, or why there is
// none, err. The caller holds o.mu.
func (o *output) kept(saved string, err error) string {
	switch {
	case err != nil:
		return "Output not kept, " + err.Error()
	case o.capped:
		return fmt.Sprintf("First %d bytes: %s", o.saved, saved)
	}
	return "All of it: " + saved
}

// preview returns the two ends of a cut output and whether the tail
// starts on a line boundary. The caller holds o.mu.
func (o *output) preview(size int) (first, last []byte, whole bool) {
	// An output within the bytes and past the lines is still whole in memory.
	first, last, whole = o.all, o.all, true
	if o.total > maxOutputBytes {
		first = o.head[:size]
		last, whole = lineStart(o.tail[len(o.tail)-size-1:])
	}
	first, last = startLines(first, outputPartLines), endLines(last, outputPartLines)
	return first, last, whole
}

// startLines returns the first whole lines of b, at most n of them. A b with
// no line end comes back without a rune cut at its end.
func startLines(b []byte, n int) []byte {
	end := 0
	for range n {
		i := bytes.IndexByte(b[end:], '\n')
		if i < 0 {
			break
		}
		end += i + 1
	}
	if end == 0 {
		return b[:runeEnd(b)]
	}
	return b[:end]
}

// endLines returns the last lines of b, at most n of them.
func endLines(b []byte, n int) []byte {
	start := len(b)
	if start > 0 && b[start-1] == '\n' {
		start--
	}
	for range n {
		start = bytes.LastIndexByte(b[:start], '\n')
		if start < 0 {
			return b
		}
	}
	return b[start+1:]
}

// lineStart returns tail, the end of an output with the byte before it, from
// its first line start, and whether it holds one. A tail inside one long
// line comes back without that byte and without a rune cut at its start.
func lineStart(tail []byte) (rest []byte, whole bool) {
	// [CONTRACT] the end of a cut output starts at a line start when it holds one.
	if i := bytes.IndexByte(tail, '\n'); i >= 0 && i+1 < len(tail) {
		return tail[i+1:], true
	}
	rest = tail[1:]
	// [DATA-LOSS] skipping more than a partial rune can erase a malformed tail.
	for i := range min(len(rest), utf8.UTFMax) {
		if utf8.RuneStart(rest[i]) {
			return rest[i:], false
		}
	}
	return rest, false
}

// runeEnd returns the length of b without a rune cut at its end.
func runeEnd(b []byte) int {
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			if utf8.FullRune(b[i:]) {
				return len(b)
			}
			return i
		}
	}
	return len(b)
}
