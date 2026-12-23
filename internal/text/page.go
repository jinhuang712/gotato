package text

import (
	"strings"
	"unicode/utf8"
)

// Cut returns the largest n <= limit such that s[:n] ends on a rune boundary.
// It is 0 when the first rune of s is longer than limit bytes. A limit of s's
// length or more returns the length.
func Cut(s string, limit int) int {
	if limit >= len(s) {
		return len(s)
	}
	if limit <= 0 {
		return 0
	}
	n := limit
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return n
}

// Prefix returns the first limit bytes of s, less a rune cut in half.
func Prefix(s string, limit int) string { return s[:Cut(s, limit)] }

// SplitLines splits text at its line breaks, and cuts a line longer than limit
// bytes into pieces of at most that many, on a rune boundary. It keeps an empty
// line as one, but for those at the end of text, which it drops.
func SplitLines(text string, limit int) []string {
	if text == "" {
		return nil
	}
	// [LIVENESS] a limit below 1 would never make progress and loop forever.
	limit = max(limit, 1)
	var out []string
	for line := range strings.SplitSeq(strings.TrimRight(text, "\n"), "\n") {
		empty := line == ""
		for len(line) > limit {
			cut := Cut(line, limit)
			if cut == 0 {
				// [LIVENESS] a limit smaller than the first rune would cut 0 bytes forever; take that rune whole.
				_, cut = utf8.DecodeRuneInString(line)
			}
			out = append(out, line[:cut])
			line = line[cut:]
		}
		if line != "" || empty {
			out = append(out, line)
		}
	}
	return out
}

// Paginate groups lines into pages of at most limit bytes, each line whole.
// read_segment and read_result page with it, and the preview of a spilled
// result counts its pages with it.
func Paginate(lines []string, limit int) [][]string {
	var pages [][]string
	var current []string
	size := 0
	for _, line := range lines {
		if len(current) > 0 && size+len(line)+1 > limit {
			pages = append(pages, current)
			current, size = nil, 0
		}
		current = append(current, line)
		size += len(line) + 1
	}
	if len(current) > 0 || len(pages) == 0 {
		pages = append(pages, current)
	}
	return pages
}
