package text

import (
	"slices"
	"strings"
)

// The four tags Gotato writes into the conversation; the core's Tag…
// constants are these. A notice is written in a tag named for its kind under
// TagSystem, such as "system:time_away" (see SystemTag); the other three are
// the tags of a Segment.
const (
	TagSystem    = "system"
	TagSegment   = "segment"
	TagToolCalls = "tool_calls"
	TagRecap     = "recap"
)

var tagNames = [...]string{TagSystem, TagSegment, TagToolCalls, TagRecap}

// IsTag reports whether name is one of the four tags.
func IsTag(name string) bool { return slices.Contains(tagNames[:], name) }

// SystemTag returns the name of the tag a notice of kind is written in:
// TagSystem, a colon and the kind. A kind that is no tag name has each
// character no tag name uses written as "_", and an empty kind gives
// TagSystem alone.
func SystemTag(kind string) string {
	if kind == "" {
		return TagSystem
	}
	// [SECURITY] a kind already in a Record cannot close its tag or open another.
	if !IsTagName(kind) {
		kind = strings.Map(func(r rune) rune {
			if r < 0x80 && isTagNameChar(byte(r)) {
				return r
			}
			return '_'
		}, kind)
	}
	return TagSystem + ":" + kind
}

// IsTagName reports whether s can name a tag: it is not empty and holds only
// ASCII letters, digits, "_" and "-".
func IsTagName(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if !isTagNameChar(s[i]) {
			return false
		}
	}
	return true
}

// EscapeTags returns s with the "<" that starts or ends one of the four tags
// written as "&lt;", matched case-insensitively: "<recap n=\"1\">",
// "<system:time_away>" and "</SYSTEM" are escaped, "<recapture>" is not. Text
// without such a "<" is returned as it is, and escaping twice changes nothing
// more.
func EscapeTags(s string) string {
	return EscapeTagsAs(s, "&lt;")
}

// EscapeTagsAs is EscapeTags with the replacement for "<" given.
func EscapeTagsAs(s, lt string) string {
	if !strings.Contains(s, "<") {
		return s
	}
	var b strings.Builder
	last := 0
	for i := range len(s) {
		if s[i] != '<' || !startsTag(s[i+1:]) {
			continue
		}
		b.WriteString(s[last:i])
		b.WriteString(lt)
		last = i + 1
	}
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// startsTag reports whether rest, the text after a "<", starts a tag name
// (after an optional "/") that ends there or at a character no name uses.
func startsTag(rest string) bool {
	rest = strings.TrimPrefix(rest, "/")
	for _, name := range tagNames {
		if endsTagName(rest, name) {
			return true
		}
	}
	return false
}

// endsTagName reports whether rest begins with name, case-insensitively, and
// name ends there or at a character no tag name uses.
func endsTagName(rest, name string) bool {
	if len(rest) < len(name) || !strings.EqualFold(rest[:len(name)], name) {
		return false
	}
	if len(rest) == len(name) {
		return true
	}
	return !isTagNameChar(rest[len(name)])
}

// isTagNameChar reports whether c can continue a tag name.
func isTagNameChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}
