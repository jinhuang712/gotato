package wire

import (
	"bytes"
	"encoding/json"

	"github.com/jinhuang712/gotato/models"
)

// A reply holds what its provider signed, for that provider to have back: the
// Signature of a reasoning Part and of a Tool Call. The Client leaves out what
// another writer signed (writer). An older Record does not say who that was, and
// a Session may change its model from one wire to another, so each wire also
// tells an artifact by its shape, which names the protocol, and leaves out one of
// another.

// artifactMark is the part of a reasoning artifact that names its protocol: the
// type of a Responses item or of an Anthropic block, or the mark this package
// puts on a Gemini thought.
type artifactMark struct {
	Type          string `json:"type"`
	GeminiThought bool   `json:"gemini_thought"`
}

// markOf reads the mark of a reasoning Part. One with no artifact, or with one
// that is not JSON, has none.
func markOf(part models.ContentPart) artifactMark {
	var mark artifactMark
	if json.Unmarshal(part.Signature, &mark) != nil {
		return artifactMark{}
	}
	return mark
}

func isResponsesReasoning(part models.ContentPart) bool {
	return markOf(part).Type == "reasoning"
}

func isAnthropicReasoning(part models.ContentPart) bool {
	kind := markOf(part).Type
	return kind == "thinking" || kind == "redacted_thinking"
}

func isGeminiReasoning(part models.ContentPart) bool {
	return markOf(part).GeminiThought
}

// isReasoningText reports whether a Part has the text of a model's thinking,
// which a chat API takes back whoever wrote it.
func isReasoningText(part models.ContentPart) bool { return part.Text != "" }

// callItemID is the item ID the Responses API gave a call, or empty when the
// Signature is another API's.
func callItemID(signature []byte) string {
	if isJSONObject(signature) {
		return ""
	}
	return string(signature)
}

// callExtra is the extra_content a chat API gave a call, or nil when the
// Signature is another API's. The Gemini wire signs a call in the same form,
// since Gemini's own chat API does.
func callExtra(signature []byte) json.RawMessage {
	if !isJSONObject(signature) {
		return nil
	}
	return signature
}

// isJSONObject reports whether data is one JSON object.
func isJSONObject(data []byte) bool {
	trimmed := bytes.TrimSpace(data)
	return len(trimmed) > 0 && trimmed[0] == '{' && json.Valid(trimmed)
}
