package wire

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// replayArguments returns a past Tool Call's arguments in a form every wire
// API accepts back: the arguments themselves when they are a JSON object, and
// {} otherwise. A call whose arguments are not an object (most often one the
// output limit cut off) never ran; the failed Tool Result after it tells the
// model why. Sending the broken text back would make the provider refuse the
// whole request, and so end the Run the Loop meant to continue.
func replayArguments(arguments []byte) []byte {
	if isJSONObject(arguments) {
		return arguments
	}
	return []byte(`{}`)
}

// isJSONObject reports whether data is one JSON object.
func isJSONObject(data []byte) bool {
	trimmed := bytes.TrimSpace(data)
	return len(trimmed) > 0 && trimmed[0] == '{' && json.Valid(trimmed)
}

// toolResultText renders a Tool Result Message as text for a provider. Every
// text-bearing Part kind counts, because a typed Tool returns its output as a
// ContentKindJSON Part; models.TextOf would drop it.
func toolResultText(message models.Message) string {
	var b strings.Builder
	for _, part := range message.Parts {
		switch part.Kind {
		case models.ContentKindText, models.ContentKindReasoning, models.ContentKindJSON:
			b.WriteString(part.Text)
		}
	}
	return b.String()
}

// toolResultOutput is the text a provider is sent for a Tool Result: its
// output, or the safe error text when it has none, or a placeholder, since no
// wire API accepts an empty one.
func toolResultOutput(message models.Message) string {
	text := toolResultCaption(message)
	if text == "" {
		text = "(no tool output)"
	}
	return text
}

// toolResultImages is the image Parts of a Tool Result that carry data.
func toolResultImages(message models.Message) []models.ContentPart {
	var images []models.ContentPart
	for _, part := range message.Parts {
		if part.Kind == models.ContentKindImage && len(part.Data) > 0 {
			images = append(images, part)
		}
	}
	return images
}

// toolResultCaption is the text that goes before a Tool Result's images: its
// output, or the safe error text when it has none; "" when it has neither.
func toolResultCaption(message models.Message) string {
	text := toolResultText(message)
	if text == "" && message.ToolResult != nil {
		text = message.ToolResult.SafeError
	}
	return text
}

// toolResultPieces is a Tool Result that holds images, in the order of its
// Parts: each run of text as one text Part, and each image that carries data.
// A result with images and no text starts with its safe error text, when it
// has one. A tool that puts the words about an image right before it has them
// sent there, which is where a model looks for them.
func toolResultPieces(message models.Message) []models.ContentPart {
	var pieces []models.ContentPart
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			pieces = append(pieces, models.ContentPart{Kind: models.ContentKindText, Text: text.String()})
			text.Reset()
		}
	}
	if toolResultText(message) == "" && message.ToolResult != nil {
		text.WriteString(message.ToolResult.SafeError)
	}
	for _, part := range message.Parts {
		switch part.Kind {
		case models.ContentKindText, models.ContentKindReasoning, models.ContentKindJSON:
			text.WriteString(part.Text)
		case models.ContentKindImage:
			if len(part.Data) > 0 {
				flush()
				pieces = append(pieces, part)
			}
		}
	}
	flush()
	return pieces
}

// imageDataURL is an image Part as a base64 data URL.
func imageDataURL(part models.ContentPart) string {
	mimeType := part.MIMEType
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(part.Data)
}

// toolSchema returns a Tool's input schema for the wire: the spec's own, or
// fallback when it has none (each wire API names its own empty schema). A
// schema that is not valid JSON is refused.
func toolSchema(spec models.ToolSpec, fallback string) (json.RawMessage, error) {
	schema := spec.InputSchema
	if len(schema) == 0 {
		schema = []byte(fallback)
	}
	if !json.Valid(schema) {
		return nil, fmt.Errorf("model: Tool %q has invalid InputSchema", spec.ID)
	}
	return json.RawMessage(schema), nil
}

// refuseReasoningConfig refuses a request that sets Sampling.ReasoningEffort
// or ReasoningSummary on a wire API that sends neither; the setting would
// otherwise be accepted and do nothing.
func refuseReasoningConfig(wire string, sampling models.Sampling) error {
	if sampling.ReasoningEffort == "" && sampling.ReasoningSummary == "" {
		return nil
	}
	return models.ErrorOf(models.CodeNotSupported, fmt.Sprintf("model: Sampling.ReasoningEffort and ReasoningSummary are not sent by %s; use the Responses wire or leave them empty", wire))
}

// refuseReasoningSummary refuses a request that sets Sampling.ReasoningSummary
// on a wire API that sends the effort and not the summary; the setting would
// otherwise be accepted and do nothing.
func refuseReasoningSummary(wire string, sampling models.Sampling) error {
	if sampling.ReasoningSummary == "" {
		return nil
	}
	return models.ErrorOf(models.CodeNotSupported, fmt.Sprintf("model: Sampling.ReasoningSummary is not sent by %s; use the Responses wire or leave it empty", wire))
}

// bearerRequest finishes an encoded body as a Request of the OpenAI wire APIs:
// the call's cache key in the body field, and its API key as a bearer token.
func bearerRequest(call Call, body []byte, cacheKeyField string, newDecoder func() Decoder) (*Request, error) {
	body, err := withCacheKeyField(body, cacheKeyField, call.CacheKey)
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	if call.APIKey != "" {
		header.Set("Authorization", "Bearer "+call.APIKey)
	}
	return &Request{Body: body, Header: header, NewDecoder: newDecoder}, nil
}
