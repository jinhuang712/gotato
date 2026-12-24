package store

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// MaxIDBytes is the longest ID, in bytes, that CheckID accepts.
const MaxIDBytes = 100

// CheckID returns ErrInvalidID, with the reason, for an ID no Store should
// keep: a blank one, one longer than MaxIDBytes, one that is not valid UTF-8 or
// has a control character, one with a path separator or "..", and one that
// starts with ".". A Store calls it first, so all of them refuse these IDs the
// same way. A Store may refuse more IDs, with ErrInvalidID too: the FileStore
// refuses one whose file name would be too long, and a SQL store keeps every
// other ID Gotato makes.
func CheckID(id string) error {
	if reason := keyProblem(id, MaxIDBytes); reason != "" {
		return fmt.Errorf("%w %q: %s", ErrInvalidID, id, reason)
	}
	return nil
}

// CheckBatch checks that entries continue position after without a gap, that a
// new Record starts with a Checkpoint, and that the Header names the Record's
// epoch: with none, the fence against a writer of a deleted Record is off. It
// returns invalid_argument for a batch that does not hold. A Store calls it
// before any write, so that all of them refuse the same batches the same way.
func CheckBatch(after uint64, entries []record.Entry, h record.Header) error {
	if h.Epoch == "" {
		return models.ErrorOf(models.CodeInvalidArgument, "store: a write names the Record's epoch (Header.Epoch)")
	}
	if len(entries) == 0 {
		return models.ErrorOf(models.CodeInvalidArgument, "store: a write has no entries")
	}
	for i, entry := range entries {
		if entry.Seq != after+uint64(i)+1 {
			return models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("store: entry %d of a write after %d has Seq %d", i, after, entry.Seq))
		}
	}
	if after == 0 && (!entries[0].IsCheckpoint() || entries[0].Layer != record.LayerFact) {
		return models.ErrorOf(models.CodeInvalidArgument, "store: a Record must start with a checkpoint")
	}
	return nil
}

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
	case strings.TrimSpace(key) == "":
		return "it is blank"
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
