package wire

import (
	"bytes"
	"encoding/json"

	"github.com/jinhuang712/gotato/models"
)

// A reply holds what its provider signed, for that provider to have back: the
// Signature of a reasoning Part and of a Tool Call. The Client leaves out what
// another writer signed (writer), so a wire is given its own artifacts alone.

// isSigned reports whether a Part has the artifact of its provider, without
// which the provider refuses the thinking back.
func isSigned(part models.ContentPart) bool { return len(part.Signature) > 0 }

// isReasoningText reports whether a Part has the text of a model's thinking,
// which a chat API takes back whoever wrote it.
func isReasoningText(part models.ContentPart) bool { return part.Text != "" }

// isJSONObject reports whether data is one JSON object.
func isJSONObject(data []byte) bool {
	trimmed := bytes.TrimSpace(data)
	return len(trimmed) > 0 && trimmed[0] == '{' && json.Valid(trimmed)
}
