package wire

import (
	"encoding/json"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// responsesItems writes the input items of one request: names are those its
// functions are sent by, and detail the one its images are read at.
type responsesItems struct {
	names  wireNames
	detail string
}

// of is the input items a history stands for: one for a user's Message or a
// Tool Result, and one or several for a reply.
func (w responsesItems) of(messages []models.Message) []any {
	input := make([]any, 0, len(messages))
	for _, message := range messages {
		switch message.Role {
		case models.RoleAssistant:
			input = append(input, w.reply(message)...)
		case models.RoleToolResult:
			input = append(input, responsesFunctionOutput{Type: "function_call_output", CallID: string(message.ToolResult.CallID), Output: w.output(message)})
		default:
			input = append(input, responsesMessage{Role: "user", Content: w.content(message.Parts)})
		}
	}
	return input
}

// content is text and images as input_text and input_image items, in the order
// of parts.
func (w responsesItems) content(parts []models.ContentPart) []any {
	content := make([]any, 0, len(parts))
	for _, part := range parts {
		if part.Kind == models.ContentKindImage {
			content = append(content, map[string]any{"type": "input_image", "detail": w.detail, "image_url": imageDataURL(part)})
		} else {
			content = append(content, map[string]any{"type": "input_text", "text": part.Text})
		}
	}
	return content
}

// output is a Tool Result's text alone as a string, or, when it holds images,
// its text and its images as items.
func (w responsesItems) output(message models.Message) any {
	if len(imagesOf(message)) == 0 {
		return resultText(message)
	}
	return w.content(message.Parts)
}

// reply is a reply as its reasoning items, its output messages and its function
// calls.
func (w responsesItems) reply(message models.Message) []any {
	calls := make([]any, 0, len(message.ToolCalls))
	for _, call := range message.ToolCalls {
		calls = append(calls, responsesFunctionCall{
			Type: "function_call", ID: callItemID(call.Signature), CallID: string(call.ID),
			Name: w.names.of(call.ToolID), Arguments: string(call.Arguments),
		})
	}
	return inOrder(message, responsesReplyItems, calls)
}

// responsesReplyItems is what a model thought and said between two of its
// calls, as reasoning items and output messages. Text Parts of one phase beside
// each other are one output message, since the provider wrote them as one.
func responsesReplyItems(parts []models.ContentPart) []any {
	items := make([]any, 0, len(parts))
	var text strings.Builder
	for i, part := range parts {
		if part.Kind == models.ContentKindReasoning {
			items = append(items, json.RawMessage(part.Signature))
			continue
		}
		text.WriteString(part.Text)
		if next := i + 1; next == len(parts) || parts[next].Kind != part.Kind || parts[next].Phase != part.Phase {
			items = append(items, responsesOutput(text.String(), part.Phase))
			text.Reset()
		}
	}
	return items
}

// responsesOutput is text the model wrote, as an output message.
func responsesOutput(text string, phase models.TextPhase) responsesOutputMessage {
	return responsesOutputMessage{
		Type: "message", Role: "assistant", Status: "completed", Phase: responsesPhaseName(phase),
		Content: []any{map[string]any{"type": "output_text", "text": text, "annotations": []any{}}},
	}
}

// responsesPhaseName is the provider's name of a phase, or empty for none.
func responsesPhaseName(phase models.TextPhase) string {
	switch phase {
	case models.TextPhaseCommentary:
		return responsesCommentary
	case models.TextPhaseAnswer:
		return responsesFinalAnswer
	}
	return ""
}

// responsesHighDetailEdge is the longest edge, in pixels, of an image the API
// reads at high detail, and shrinks a larger one to.
const responsesHighDetailEdge = 2048

// responsesImageDetail is the detail a model's images are read at. A model that
// reads an image larger than high detail holds is sent each at its own size,
// which the API would otherwise shrink.
func responsesImageDetail(facts models.ModelFacts) string {
	if facts.ImageEdgePixels > responsesHighDetailEdge {
		return "original"
	}
	return "auto"
}
