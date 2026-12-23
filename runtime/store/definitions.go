package store

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxDefinitionKeyBytes is the longest kind or name, in bytes, that
// CheckDefinitionKey accepts.
const MaxDefinitionKeyBytes = 128

// CheckDefinitionKey returns ErrInvalidID, with the reason, for a kind or name
// no Definitions store should keep: an empty one, one longer than
// MaxDefinitionKeyBytes, one that is not valid UTF-8 or has a control
// character, one with a path separator or "..", and one that starts with ".".
// A store calls it first, so all of them refuse the same keys the same way.
func CheckDefinitionKey(kind, name string) error {
	for _, part := range []struct{ what, s string }{{"kind", kind}, {"name", name}} {
		if reason := keyProblem(part.s, MaxDefinitionKeyBytes); reason != "" {
			return fmt.Errorf("%w: definition %s %q: %s", ErrInvalidID, part.what, part.s, reason)
		}
	}
	return nil
}

// keyProblem is why no store should keep something under key, or "": every
// store must be able to name it, a file store by a file of its own.
func keyProblem(key string, maxBytes int) string {
	switch {
	case key == "":
		return "it is empty"
	case len(key) > maxBytes:
		return fmt.Sprintf("it is longer than %d bytes", maxBytes)
	case !utf8.ValidString(key):
		return "it is not valid UTF-8"
	case strings.IndexFunc(key, unicode.IsControl) >= 0:
		return "it has a control character"
	case strings.ContainsAny(key, `/\`):
		return "it has a path separator"
	case strings.Contains(key, ".."):
		return `it has ".."`
	case strings.HasPrefix(key, "."):
		return `it starts with "."`
	}
	return ""
}
