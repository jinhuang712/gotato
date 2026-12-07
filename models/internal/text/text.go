// Package text holds the string helpers of the model layer. It imports only
// the standard library.
package text

import "unicode/utf8"

// The four tags Gotato writes into the conversation, with the values the
// runtime gives them.
const (
	TagSystem    = "system"
	TagSegment   = "segment"
	TagToolCalls = "tool_calls"
	TagRecap     = "recap"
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
