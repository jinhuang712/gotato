package wire

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// responsesItems writes the input items of one request: names are those its
// functions are sent by, and detail the one its images are read at.
type responsesItems struct {
	names  toolNames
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

// reply is a reply as its Parts in their order, each a reasoning item or an
// output message, and then its function calls.
func (w responsesItems) reply(message models.Message) []any {
	items := make([]any, 0, len(message.Parts)+len(message.ToolCalls))
	// Text Parts of one phase beside each other are one output message, since
	// the provider wrote them as one.
	var text strings.Builder
	for i, part := range message.Parts {
		if part.Kind == models.ContentKindReasoning {
			items = append(items, json.RawMessage(part.Signature))
			continue
		}
		text.WriteString(part.Text)
		if next := i + 1; next == len(message.Parts) || message.Parts[next].Kind != part.Kind || message.Parts[next].Phase != part.Phase {
			items = append(items, responsesOutput(text.String(), part.Phase))
			text.Reset()
		}
	}
	for _, call := range message.ToolCalls {
		items = append(items, responsesFunctionCall{
			Type: "function_call", ID: callItemID(call.Signature), CallID: string(call.ID),
			Name: w.names.of(call.ToolID), Arguments: string(call.Arguments),
		})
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

// unpackedCallIDs is messages with the call IDs of the first Sessions in the
// form of today: those hold the provider's item ID after a "|" in the call ID,
// where a call has a Signature for it now.
//
// [CONTRACT] a Session saved before a call had a Signature may still hold such an ID; without this its history is refused.
func unpackedCallIDs(messages []models.Message) []models.Message {
	out := slices.Clone(messages)
	for i, message := range out {
		if message.ToolResult != nil {
			result := *message.ToolResult
			result.CallID, _ = unpackedCallID(result.CallID)
			out[i].ToolResult = &result
		}
		out[i].ToolCalls = slices.Clone(message.ToolCalls)
		for j, call := range message.ToolCalls {
			id, item := unpackedCallID(call.ID)
			out[i].ToolCalls[j].ID = id
			if item != "" && callItemID(call.Signature) == "" {
				out[i].ToolCalls[j].Signature = []byte(item)
			}
		}
	}
	return out
}

// unpackedCallID is the two IDs in a packed call ID, or the ID alone.
func unpackedCallID(packed models.ToolCallID) (id models.ToolCallID, item string) {
	before, item, _ := strings.Cut(string(packed), "|")
	return models.ToolCallID(before), item
}
