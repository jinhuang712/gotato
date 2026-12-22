package core

import (
	"bytes"
	"image"
	_ "image/gif"  // an image Part is measured by its header
	_ "image/jpeg" // an image Part is measured by its header
	_ "image/png"  // an image Part is measured by its header
	"strings"

	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// bytesPerToken is the bytes a part counts as one token.
const bytesPerToken = 4

const (
	// pixelsPerImageToken is the pixels of an image a model reads as one
	// token, by Anthropic's rule of width*height/750.
	pixelsPerImageToken = 750
	// unmeasuredImageTokens is what an image counts whose size cannot be read.
	unmeasuredImageTokens = 1600
)

// contextParts estimates each part of the request built from built: the
// instruction and the tools come from request, the Messages from built. A
// piece is sized by the bytes of what the model reads, sent once: the text,
// a Tool call's ID, Tool and arguments, a Tool Result's output. A Message cut
// off mid-stream that is not sent (cutOffHidden) counts nowhere. A part is its bytes over 4,
// rounded up: each tokenizer packs bytes at its own rate, so the parts tell how
// the request divides and the provider's count of it tells its size.
func contextParts(built ModelContext, request models.ModelRequest) []ContextPart {
	var parts partSizes
	parts.addInstruction(built.System, len(request.SystemInstructions))
	for _, spec := range request.Tools {
		parts.add(ContextPartKindTools, toolSource(spec.ID), toolBytes(spec))
	}
	toolOf := map[models.ToolCallID]string{}
	for i := range built.Messages {
		message := &built.Messages[i]
		if cutOffHidden(built.Messages, i) {
			continue
		}
		if number, ok := text.SegmentOfMessage(string(message.ID)); ok {
			parts.add(ContextPartKindSegment, number, messageBytes(message))
			continue
		}
		parts.addMessage(message, toolOf)
	}
	return parts.tokens()
}

// requestBytes is the bytes the model reads of request's instruction and tool
// definitions.
func requestBytes(request models.ModelRequest) int {
	n := len(request.SystemInstructions)
	for _, spec := range request.Tools {
		n += toolBytes(spec)
	}
	return n
}

// toolBytes is the bytes of a Tool's definition: its ID, its description and
// its input schema.
func toolBytes(spec models.ToolSpec) int {
	return len(spec.ID) + len(spec.Description) + len(spec.InputSchema)
}

// toolSource is the Name of the tools part a Tool's definition counts in: the
// ToolSet's name for a Tool qualified under one, the ID itself for any other.
func toolSource(id string) string {
	if set, _, qualified := strings.Cut(id, "."); qualified {
		return set
	}
	return id
}

// partSizes gathers the bytes of each part, in the order the request first
// holds them.
type partSizes struct {
	parts []ContextPart
	bytes []int
	index map[partKey]int
}

type partKey struct {
	kind ContextPartKind
	name string
}

func (s *partSizes) add(kind ContextPartKind, name string, n int) {
	if s.index == nil {
		s.index = map[partKey]int{}
	}
	key := partKey{kind, name}
	i, ok := s.index[key]
	if !ok {
		i = len(s.parts)
		s.index[key] = i
		s.parts = append(s.parts, ContextPart{Kind: kind, Name: name})
		s.bytes = append(s.bytes, 0)
	}
	s.bytes[i] += n
}

// addInstruction adds the instruction of size bytes, which ends with blocks
// as renderSystem lays them out: the text the blocks leave, then each tagged
// block under its tag. An untagged block is text of the instruction.
func (s *partSizes) addInstruction(blocks []ContextBlock, size int) {
	tagged := make([]int, len(blocks))
	for i, block := range blocks {
		if block.Tag != "" {
			// A block and the newline that joins it to the one before.
			tagged[i] = len(renderBlocks(blocks[i:i+1])) + 1
			size -= tagged[i]
		}
	}
	s.add(ContextPartKindInstruction, "", max(size, 0))
	for i, block := range blocks {
		if tagged[i] > 0 {
			s.add(ContextPartKindInstruction, block.Tag, tagged[i])
		}
	}
}

// addMessage adds a Message that no Segment rendered. toolOf maps each Tool
// call seen so far to its Tool, which names the part of its result.
func (s *partSizes) addMessage(message *models.Message, toolOf map[models.ToolCallID]string) {
	switch message.Role {
	case models.RoleNotice:
		s.add(ContextPartKindNotice, "", messageBytes(message))
	case models.RoleToolResult:
		name := ""
		if message.ToolResult != nil {
			name = toolOf[message.ToolResult.CallID]
		}
		s.add(ContextPartKindToolResult, name, messageBytes(message))
	case models.RoleAssistant:
		for _, part := range message.Parts {
			kind := ContextPartKindReply
			if part.Kind == models.ContentKindReasoning {
				kind = ContextPartKindReasoning
			}
			s.add(kind, "", partBytes(part))
		}
		for _, call := range message.ToolCalls {
			toolOf[call.ID] = call.ToolID
			s.add(ContextPartKindToolCall, call.ToolID, callBytes(call))
		}
	default:
		s.add(ContextPartKindUser, "", messageBytes(message))
	}
}

// tokens is the parts in tokens.
func (s *partSizes) tokens() []ContextPart {
	parts := make([]ContextPart, len(s.parts))
	for i, part := range s.parts {
		part.Tokens = (s.bytes[i] + bytesPerToken - 1) / bytesPerToken
		parts[i] = part
	}
	return parts
}

// messageBytes is the bytes the model reads of a Message: a notice as it is
// rendered, or the Parts, the Tool calls, and for a Tool Result the ID of its
// call and its output, which is the safe error text when the Parts hold none.
func messageBytes(message *models.Message) int {
	if message.Role == models.RoleNotice {
		return len(renderNotice(*message))
	}
	n := 0
	for _, part := range message.Parts {
		n += partBytes(part)
	}
	for _, call := range message.ToolCalls {
		n += callBytes(call)
	}
	if result := message.ToolResult; result != nil {
		n += len(result.CallID)
		if n == len(result.CallID) {
			n += len(result.SafeError)
		}
	}
	return n
}

// partBytes is the bytes of a Part: its text, the bytes that stand for an
// image's tokens, or the data of a file. A reasoning signature is left out: a
// provider counts little or nothing for it.
func partBytes(part models.ContentPart) int {
	if part.Text != "" {
		return len(part.Text)
	}
	if part.Kind == models.ContentKindImage && len(part.Data) > 0 {
		return imageTokens(part.Data) * bytesPerToken
	}
	return len(part.Data)
}

// imageTokens is the tokens a model reads of an image: its pixels over 750,
// or 1,600 when its size cannot be read. A model reads an image by its pixels,
// so its bytes would count a 500 KB screenshot as 125k tokens.
func imageTokens(data []byte) int {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	// [LIMITATION] a format the standard library cannot read, such as WebP, counts as a typical image.
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		return unmeasuredImageTokens
	}
	return max(1, config.Width*config.Height/pixelsPerImageToken)
}

// callBytes is the bytes of a Tool call: its ID, its Tool and its arguments, as
// the Model wrote them.
func callBytes(call models.ToolCall) int {
	toolID, arguments := call.Written()
	return len(call.ID) + len(toolID) + len(arguments)
}

// messagesBytes is the bytes the model reads of messages, those cut off
// mid-stream and not sent left out.
func messagesBytes(messages []models.Message) int {
	n := 0
	for i := range messages {
		if !cutOffHidden(messages, i) {
			n += messageBytes(&messages[i])
		}
	}
	return n
}
