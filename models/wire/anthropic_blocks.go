package wire

import (
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/jinhuang712/gotato/models"
)

// anthropicUserBlocks encodes the text and image parts of a user turn.
func anthropicUserBlocks(message models.Message) []anthropicBlock {
	var blocks []anthropicBlock
	for _, part := range message.Parts {
		switch part.Kind {
		case models.ContentKindText, models.ContentKindJSON:
			if part.Text != "" {
				blocks = append(blocks, anthropicBlock{"type": "text", "text": part.Text})
			}
		case models.ContentKindImage:
			if len(part.Data) == 0 {
				continue
			}
			blocks = append(blocks, anthropicImageBlock(part))
		}
	}
	return blocks
}

// anthropicImageBlock encodes an image Part as a base64 image block.
func anthropicImageBlock(part models.ContentPart) anthropicBlock {
	return anthropicBlock{"type": "image", "source": map[string]any{
		"type": "base64", "media_type": part.MIMEType, "data": base64.StdEncoding.EncodeToString(part.Data),
	}}
}

// anthropicToolResultContent is a Tool Result's content: its text alone as a
// string, or, when it holds images, its text and its images as blocks, in the
// order of its Parts.
func anthropicToolResultContent(message models.Message) any {
	if len(toolResultImages(message)) == 0 {
		return toolResultOutput(message)
	}
	pieces := toolResultPieces(message)
	content := make([]anthropicBlock, 0, len(pieces))
	for _, piece := range pieces {
		if piece.Kind == models.ContentKindImage {
			content = append(content, anthropicImageBlock(piece))
		} else {
			content = append(content, anthropicBlock{"type": "text", "text": piece.Text})
		}
	}
	return content
}

// anthropicToolResultBlock encodes a Tool Result as one tool_result block.
func anthropicToolResultBlock(message models.Message) anthropicBlock {
	content := anthropicToolResultContent(message)
	callID := ""
	failed := false
	if message.ToolResult != nil {
		callID = string(message.ToolResult.CallID)
		failed = message.ToolResult.Status != "" && message.ToolResult.Status != models.ToolResultStatusOK
	}
	block := anthropicBlock{"type": "tool_result", "tool_use_id": callID, "content": content}
	if failed {
		block["is_error"] = true
	}
	return block
}

// appendAnthropicToolUses appends a tool_use block for each Tool Call.
func appendAnthropicToolUses(blocks []anthropicBlock, calls []models.ToolCall, names map[string]string) ([]anthropicBlock, error) {
	for _, call := range calls {
		name, err := assignFunctionName(names, call.ToolID)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, anthropicBlock{"type": "tool_use", "id": string(call.ID), "name": name, "input": json.RawMessage(replayArguments(call.Arguments))})
	}
	return blocks, nil
}

// appendAnthropicAssistantPart appends the block of one assistant part, if the wire keeps it.
func appendAnthropicAssistantPart(blocks []anthropicBlock, part models.ContentPart) ([]anthropicBlock, error) {
	switch part.Kind {
	case models.ContentKindReasoning:
		// Only a signed provider block can be replayed; plain
		// reasoning text stays in the transcript.
		if len(part.Signature) == 0 {
			return blocks, nil
		}
		block, err := anthropicReasoningBlock(part.Signature)
		if err != nil {
			return nil, err
		}
		return append(blocks, block), nil
	case models.ContentKindText:
		if part.Text != "" {
			return append(blocks, anthropicBlock{"type": "text", "text": part.Text}), nil
		}
	case models.ContentKindImage, models.ContentKindJSON:
		if len(part.Data) > 0 || part.Text != "" {
			return nil, fmt.Errorf("model: assistant content kind %q is unsupported", part.Kind)
		}
	}
	return blocks, nil
}

// anthropicSystemRole is the role of a system message among the messages.
const anthropicSystemRole = "system"

// encodeMessages adds the Messages to the request and records in ends where
// the last block of each one ended up; a Message with no blocks gets message
// -1. A notice goes as a system message where noticesAsSystem says so.
func (p *anthropicRequest) encodeMessages(ends []blockRef, messages []models.Message, names map[string]string, layout *deferredLayout, facts models.ModelFacts) error {
	roles, sent, err := sentMessages(messages, names, layout, facts)
	if err != nil {
		return err
	}
	for i, blocks := range sent {
		if len(blocks) == 0 {
			ends[i] = blockRef{message: -1}
			continue
		}
		ends[i] = p.appendBlocks(roles[i], blocks)
	}
	return nil
}

// sentMessages returns the role and the blocks each Message is sent as.
func sentMessages(messages []models.Message, names map[string]string, layout *deferredLayout, facts models.ModelFacts) ([]string, [][]anthropicBlock, error) {
	start := roundStart(messages)
	roles, sent := make([]string, len(messages)), make([][]anthropicBlock, len(messages))
	for i, message := range messages {
		role, blocks, err := anthropicBlocks(message, names, keepsReasoning(facts.RoundReasoning, i, start))
		if err != nil {
			return nil, nil, err
		}
		if err := addToolReferences(blocks, layout.references(message.ToolResult), names); err != nil {
			return nil, nil, err
		}
		roles[i], sent[i] = role, blocks
	}
	if facts.MidSystem {
		for _, i := range noticesAsSystem(messages, sent) {
			roles[i] = anthropicSystemRole
		}
	}
	return roles, sent, nil
}

// noticesAsSystem returns the Messages that are notices to send as a system
// message, given the blocks each Message is sent as. The provider takes a
// system message only right after a user turn, a Tool Result among them, and
// only as the last message or before an assistant turn, and it takes several
// in a row as one. So a run of notices is sent so when the Message before it
// is the user's or a Tool Result, the Message after it is a reply or there is
// none, and it holds text alone; any other notice stays text in the user turn
// beside it. The answer for a notice does not change as Messages are added
// after the reply that follows it, so the bytes already sent stay the same.
func noticesAsSystem(messages []models.Message, sent [][]anthropicBlock) []int {
	// A Message that is sent as no block has no place among the messages.
	var placed []int
	for i := range messages {
		if len(sent[i]) > 0 {
			placed = append(placed, i)
		}
	}
	var out []int
	for at := 0; at < len(placed); {
		end := noticeRunEnd(messages, placed, at)
		if end == at {
			at++
			continue
		}
		if takesSystem(messages, placed, at, end) && textAlone(sent, placed[at:end]) {
			out = append(out, placed[at:end]...)
		}
		at = end
	}
	return out
}

// noticeRunEnd returns where the run of notices that starts at placed[at]
// ends, which is at itself when placed[at] is no notice.
func noticeRunEnd(messages []models.Message, placed []int, at int) int {
	end := at
	for end < len(placed) && messages[placed[end]].Role == models.RoleNotice {
		end++
	}
	return end
}

// takesSystem reports whether the run placed[at:end] sits where the provider
// takes a system message: after a Message that is not a reply, and last or
// before a reply.
func takesSystem(messages []models.Message, placed []int, at, end int) bool {
	if at == 0 || messages[placed[at-1]].Role == models.RoleAssistant {
		return false
	}
	return end == len(placed) || messages[placed[end]].Role == models.RoleAssistant
}

// textAlone reports whether the Messages of run are sent as text blocks alone.
func textAlone(sent [][]anthropicBlock, run []int) bool {
	for _, i := range run {
		for _, block := range sent[i] {
			if block["type"] != "text" {
				return false
			}
		}
	}
	return true
}

// addToolReferences replaces the content of a single tool_result block with
// its content as blocks followed by a tool_reference block for each tool in
// refs.
func addToolReferences(blocks []anthropicBlock, refs []string, names map[string]string) error {
	if len(refs) == 0 || len(blocks) != 1 {
		return nil
	}
	content, isBlocks := blocks[0]["content"].([]anthropicBlock)
	if !isBlocks {
		content = []anthropicBlock{{"type": "text", "text": blocks[0]["content"]}}
	}
	for _, id := range refs {
		name, err := assignFunctionName(names, id)
		if err != nil {
			return err
		}
		content = append(content, anthropicBlock{"type": "tool_reference", "tool_name": name})
	}
	blocks[0]["content"] = content
	return nil
}

// appendBlocks adds blocks to the request's messages and returns where the
// last one is.
func (p *anthropicRequest) appendBlocks(role string, blocks []anthropicBlock) blockRef {
	// The API alternates roles: consecutive Tool Results and user turns
	// join one user message, in order.
	if last := len(p.Messages) - 1; last >= 0 && p.Messages[last].Role == role {
		p.Messages[last].Content = append(p.Messages[last].Content, blocks...)
	} else {
		p.Messages = append(p.Messages, anthropicMessage{Role: role, Content: blocks})
	}
	last := len(p.Messages) - 1
	return blockRef{message: last, block: len(p.Messages[last].Content) - 1}
}
