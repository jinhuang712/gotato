package sandbox

import (
	"bytes"
	"fmt"
	"strings"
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
		return cleanTerminalText(string(o.all))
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
		how = " " + saved.ReadLines(from, to)
	}
	note := fmt.Sprintf("[Output cut here: lines %d to %d of %d, %d of %d bytes.%s %s]\n", from, to, total, o.total-len(first)-len(last), o.total, how, o.kept(saved.Ref, err))
	if !bytes.HasSuffix(first, []byte("\n")) {
		note = "\n" + note
	}
	return cleanTerminalText(string(first)) + note + cleanTerminalText(string(last))
}

// cleanTerminalText strips ANSI escape sequences, NUL bytes, and carriage-return
// progress overwrites from text sent to the model while leaving ordinary text
// untouched.
func cleanTerminalText(s string) string {
	if !strings.ContainsAny(s, "\x1b\r\x00") {
		return s
	}
	stripped := stripANSIAndNUL(s)
	return collapseCarriageReturns(stripped)
}

// maxOSCLen bounds scanning for an OSC terminator so an unterminated ESC ]
// never swallows the rest of a command's output.
const (
	maxOSCLen        = 256
	charsetEscapeLen = 3
)

func stripANSIAndNUL(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		switch s[i] {
		case 0:
			// Preserve separation for NUL-delimited streams such as find -print0.
			b.WriteByte(' ')
			i++
		case '\x1b':
			i = skipEscape(s, i)
		default:
			b.WriteByte(s[i])
			i++
		}
	}
	return b.String()
}

func skipEscape(s string, i int) int {
	if i+1 >= len(s) {
		return i + 1
	}
	switch s[i+1] {
	case '[':
		return skipCSI(s, i+2)
	case ']':
		return skipOSC(s, i+2)
	case '(', ')', '*', '+':
		// 3-byte G0-G3 charset selection sequences such as tput sgr0's ESC ( B.
		return min(len(s), i+charsetEscapeLen)
	default:
		return i + 2
	}
}

func skipCSI(s string, i int) int {
	for i < len(s) {
		if s[i] >= 0x40 && s[i] <= 0x7e {
			return i + 1
		}
		i++
	}
	return i
}

func skipOSC(s string, start int) int {
	end := min(len(s), start+maxOSCLen)
	for i := start; i < end; i++ {
		if s[i] == '\n' {
			return start
		}
		if s[i] == '\x07' {
			return i + 1
		}
		if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '\\' {
			return i + 2
		}
	}
	// Unterminated OSC: drop only the ESC ] prefix rather than swallowing trailing text.
	return start
}

func collapseCarriageReturns(s string) string {
	if !strings.ContainsRune(s, '\r') {
		return s
	}
	var out strings.Builder
	out.Grow(len(s))
	for len(s) > 0 {
		line, rest, hasNL := strings.Cut(s, "\n")
		line = strings.TrimRight(line, "\r")
		if idx := strings.LastIndexByte(line, '\r'); idx >= 0 {
			line = line[idx+1:]
		}
		out.WriteString(line)
		if hasNL {
			out.WriteByte('\n')
		}
		s = rest
	}
	return out.String()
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
