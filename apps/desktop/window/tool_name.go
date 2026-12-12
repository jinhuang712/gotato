package window

import (
	"strings"
	"unicode"
)

// toolName is the ID of a tool the window has no verb for, such as one of an
// MCP server, written as words, since the line speaks the person's words and
// not the runtime's: its parts, which an underscore, a dash, a dot or a capital
// starts, apart and in lower case, but one all in capitals, and the first
// letter a capital. "weather_lookup" is "Weather lookup", "github__getPR" is
// "Github get PR".
func toolName(id string) string {
	var words []string
	for _, part := range strings.FieldsFunc(id, toolNameBreak) {
		for _, word := range camelWords(part) {
			if strings.ToUpper(word) != word {
				word = strings.ToLower(word)
			}
			words = append(words, word)
		}
	}
	if len(words) == 0 {
		return id
	}
	return capitalized(strings.Join(words, " "))
}

// toolNameBreak reports whether r parts two words of a tool's ID.
func toolNameBreak(r rune) bool { return r == '_' || r == '-' || r == '.' || unicode.IsSpace(r) }

// camelWords is a word written in camel case as its words: a new one starts at
// a capital after a small letter or a digit.
func camelWords(word string) []string {
	runes := []rune(word)
	var words []string
	start := 0
	for i := 1; i < len(runes); i++ {
		if unicode.IsUpper(runes[i]) && !unicode.IsUpper(runes[i-1]) {
			words = append(words, string(runes[start:i]))
			start = i
		}
	}
	return append(words, string(runes[start:]))
}
