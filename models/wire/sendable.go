package wire

import (
	"cmp"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// ownForms are what a wire takes back in the form a provider wrote it.
type ownForms struct {
	// reasoning reports whether the wire takes a reasoning Part of a reply.
	reasoning func(models.ContentPart) bool
	// callID reports whether the wire takes the ID of a call as it is. Any other
	// ID is sent by its plain name.
	callID func(string) bool
}

// sendable is request as every wire sends it, so that what is sent is decided
// once and a wire only says how it is written. own is what the wire takes back
// as it was written. After it:
//
//   - every Message has something to send, and the cache breakpoints after a
//     Message point at those left;
//   - a user's Message, and a notice, holds text, and images with data and a
//     type;
//   - a reply holds text and the reasoning its wire takes back, and its calls
//     are as the model wrote them, with a JSON object for arguments;
//   - a Tool Result names its call, and holds its output as text and images in
//     their order, or its safe error as text;
//   - a call and its Tool Result have one ID, in a form the wire takes.
//
// With ModelFacts.RoundReasoning, a reply before the current Round is sent
// without its reasoning. A provider that takes only the current Round's needs
// it back only inside the tool loop in progress. What is left out is always
// every reasoning artifact from the start of the Transcript up to the Round,
// and it is never sent again, so a provider's check of the prefix a thinking
// block was written under still holds for every block that is sent.
func sendable(request models.ModelRequest, facts models.ModelFacts, own ownForms) (models.ModelRequest, error) {
	ids, err := newWireNames(callIDs(request.Messages), own.callID)
	if err != nil {
		return models.ModelRequest{}, err
	}
	reasoned := 0
	if facts.RoundReasoning {
		reasoned = roundStart(request.Messages) + 1
	}
	messages := make([]models.Message, 0, len(request.Messages))
	places := make(map[int]int, len(request.Messages))
	for i, message := range request.Messages {
		takes := own.reasoning
		if i < reasoned {
			takes = nil
		}
		message, err := sendableMessage(message, takes, ids)
		if err != nil {
			return models.ModelRequest{}, err
		}
		if len(message.Parts) > 0 || len(message.ToolCalls) > 0 || message.Role == models.RoleToolResult {
			places[i] = len(messages)
			messages = append(messages, message)
		}
	}
	request.Messages = messages
	request.CacheBreakpoints = movedBreakpoints(request.CacheBreakpoints, places)
	return request, nil
}

// roundStart returns the index of the last user Message: where the current
// Round starts, or -1 when there is none. A Round is a user Message and every
// reply and Tool Result after it. A Steer is a user Message, so it starts a
// new Round; a Continue without a new prompt stays in the Round it resumes;
// Tool Results have a role of their own and never start one, and neither does
// a runtime notice: it is not the user speaking.
func roundStart(messages []models.Message) int {
	for i, message := range slices.Backward(messages) {
		if message.Role == models.RoleUser {
			return i
		}
	}
	return -1
}

// movedBreakpoints is points with each one after a Message at the place that
// Message has now, and without those after a Message that is not sent.
func movedBreakpoints(points []models.CacheBreakpoint, places map[int]int) []models.CacheBreakpoint {
	moved := make([]models.CacheBreakpoint, 0, len(points))
	for _, point := range points {
		if point.After == models.CacheAnchorAfterMessage {
			place, sent := places[point.Index]
			if !sent {
				continue
			}
			point.Index = place
		}
		moved = append(moved, point)
	}
	return moved
}

// sendableMessage is message as sendable promises it, with its call IDs as ids
// names them. takes is nil for a reply that is sent without its reasoning.
func sendableMessage(message models.Message, takes func(models.ContentPart) bool, ids wireNames) (models.Message, error) {
	var err error
	switch message.Role {
	case models.RoleUser, models.RoleNotice:
		message.Parts, err = userParts(message.Parts)
	case models.RoleAssistant:
		message.Parts, err = replyParts(message.Parts, takes)
		message.ToolCalls = replyCalls(message.ToolCalls, ids)
		if takes == nil {
			forgetItems(message.ToolCalls)
		}
	case models.RoleToolResult:
		if message.ToolResult == nil || message.ToolResult.CallID == "" {
			return models.Message{}, refused("a Tool Result has no call ID")
		}
		message.Parts = resultParts(message)
		result := *message.ToolResult
		result.CallID = sentCallID(result.CallID, ids)
		message.ToolResult = &result
	default:
		return models.Message{}, refused("unsupported Message role %q", message.Role)
	}
	return message, err
}

// userParts is what a person or a notice says: text, JSON as the text it is,
// and images. Reasoning is a model's, and none of it is sent.
func userParts(parts []models.ContentPart) ([]models.ContentPart, error) {
	var out []models.ContentPart
	for _, part := range parts {
		switch part.Kind {
		case models.ContentKindText, models.ContentKindJSON:
			if part.Text != "" {
				out = append(out, models.ContentPart{Kind: models.ContentKindText, Text: part.Text})
			}
		case models.ContentKindImage:
			if len(part.Data) > 0 {
				out = append(out, typedImage(part))
			}
		case models.ContentKindReasoning:
		default:
			return nil, unsupportedPart(part)
		}
	}
	return out, nil
}

// replyParts is the text of a reply, and the reasoning takes reports the wire
// takes back.
func replyParts(parts []models.ContentPart, takes func(models.ContentPart) bool) ([]models.ContentPart, error) {
	var out []models.ContentPart
	for _, part := range parts {
		switch {
		case part.Kind == models.ContentKindReasoning:
			if takes != nil && takes(part) {
				out = append(out, part)
			}
		case part.Text == "" && len(part.Data) == 0:
		case part.Kind == models.ContentKindText:
			out = append(out, part)
		default:
			return nil, unsupportedPart(part)
		}
	}
	return out, nil
}

func unsupportedPart(part models.ContentPart) error {
	return refused("a Message of its role cannot hold content of the kind %q", part.Kind)
}

// replyCalls is calls as the model wrote them. A call whose arguments are not a
// JSON object, most often one the output limit cut off, never ran, and the
// failed Tool Result after it tells the model why: it is sent with {}, since a
// provider would refuse the whole request for the broken text, and so end the
// Run the Loop meant to continue.
func replyCalls(calls []models.ToolCall, ids wireNames) []models.ToolCall {
	out := make([]models.ToolCall, 0, len(calls))
	for _, call := range calls {
		id, arguments := call.Written()
		if !isJSONObject(arguments) {
			arguments = []byte(emptyJSONObject)
		}
		signature := call.Signature
		if _, item := unpackedCallID(call.ID); item != "" && callItemID(signature) == "" {
			signature = []byte(item)
		}
		out = append(out, models.ToolCall{ID: sentCallID(call.ID, ids), ToolID: id, Arguments: arguments, Signature: signature})
	}
	return out
}

// callIDs is the ID of every call and of every Tool Result of messages, with
// repeats.
func callIDs(messages []models.Message) []string {
	var ids []string
	for _, message := range messages {
		for _, call := range message.ToolCalls {
			id, _ := unpackedCallID(call.ID)
			ids = append(ids, id)
		}
		if message.ToolResult != nil {
			id, _ := unpackedCallID(message.ToolResult.CallID)
			ids = append(ids, id)
		}
	}
	return ids
}

// sentCallID is the ID a call or its Tool Result is sent with.
func sentCallID(id models.ToolCallID, ids wireNames) models.ToolCallID {
	own, _ := unpackedCallID(id)
	return models.ToolCallID(ids.of(own))
}

// responsesCallItem is what the item ID of a function call begins with in the
// Responses API.
const responsesCallItem = "fc_"

// unpackedCallID is a call's ID, and the item ID of the Responses API that the
// first Sessions kept after a "|" in it, where a call has a Signature for it now.
// Any other ID with a "|" is a provider's own, and whole.
//
// [CONTRACT] a Session saved before a call had a Signature may still hold such an ID; without this its history is refused.
func unpackedCallID(packed models.ToolCallID) (id, item string) {
	id, item, _ = strings.Cut(string(packed), "|")
	if !strings.HasPrefix(item, responsesCallItem) {
		return string(packed), ""
	}
	return id, item
}

// anyCallID is the rule of a wire that takes every ID back: its providers
// write IDs in forms of their own, such as functions.read:0, and some models
// read them.
func anyCallID(string) bool { return true }

// forgetItems takes the provider's item IDs off calls whose reasoning is left
// out, so none names an output its reasoning came with.
func forgetItems(calls []models.ToolCall) {
	for i := range calls {
		if callItemID(calls[i].Signature) != "" {
			calls[i].Signature = nil
		}
	}
}

// resultParts is a Tool Result's output in the order of its Parts: each run of
// text as one Part, JSON among it, since a typed Tool returns its output so,
// and each image that carries data. A result with no text begins with its safe
// error, when it has one. A tool that puts the words about an image right
// before it has them sent there, which is where a model looks for them.
func resultParts(message models.Message) []models.ContentPart {
	var (
		out     []models.ContentPart
		pending strings.Builder
		spoke   bool
	)
	flush := func() {
		if pending.Len() > 0 {
			out = append(out, models.ContentPart{Kind: models.ContentKindText, Text: pending.String()})
			pending.Reset()
		}
	}
	for _, part := range message.Parts {
		switch part.Kind {
		case models.ContentKindText, models.ContentKindReasoning, models.ContentKindJSON:
			pending.WriteString(part.Text)
			spoke = spoke || part.Text != ""
		case models.ContentKindImage:
			if len(part.Data) > 0 {
				flush()
				out = append(out, typedImage(part))
			}
		}
	}
	flush()
	if safeError := message.ToolResult.SafeError; !spoke && safeError != "" {
		out = slices.Insert(out, 0, models.ContentPart{Kind: models.ContentKindText, Text: safeError})
	}
	return out
}

// typedImage is an image Part with a MIME type, which every provider asks for.
func typedImage(part models.ContentPart) models.ContentPart {
	part.MIMEType = cmp.Or(part.MIMEType, "application/octet-stream")
	return part
}

// imagesOf is the image Parts of a sendable Message.
func imagesOf(message models.Message) []models.ContentPart {
	var images []models.ContentPart
	for _, part := range message.Parts {
		if part.Kind == models.ContentKindImage {
			images = append(images, part)
		}
	}
	return images
}

// resultText is the text of a sendable Tool Result, or a placeholder, since no
// wire API accepts an empty one.
func resultText(message models.Message) string {
	return cmp.Or(models.TextOf(message), "(no tool output)")
}

// resultFailed reports whether the call of a sendable Tool Result failed.
func resultFailed(message models.Message) bool {
	return message.ToolResult.Status != "" && message.ToolResult.Status != models.ToolResultStatusOK
}
