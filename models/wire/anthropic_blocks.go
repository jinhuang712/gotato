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

// encodeMessages adds the Messages to the request and records in ends where
// the last block of each one ended up; a Message with no blocks gets message
// -1.
func (p *anthropicRequest) encodeMessages(ends []blockRef, messages []models.Message, names map[string]string, layout *deferredLayout, roundReasoning bool) error {
	start := roundStart(messages)
	for i, message := range messages {
		role, blocks, err := anthropicBlocks(message, names, keepsReasoning(roundReasoning, i, start))
		if err != nil {
			return err
		}
		if err := addToolReferences(blocks, layout.references(message.ToolResult), names); err != nil {
			return err
		}
		if len(blocks) == 0 {
			ends[i] = blockRef{message: -1}
			continue
		}
		ends[i] = p.appendBlocks(role, blocks)
	}
	return nil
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
