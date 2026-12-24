package wire

import (
	"encoding/base64"
	"encoding/json"
	"slices"

	"github.com/jinhuang712/gotato/models"
)

// The roles of a message.
const (
	anthropicRoleSystem    = "system"
	anthropicRoleUser      = "user"
	anthropicRoleAssistant = "assistant"
)

// addMessages adds the history to the request and returns, for each Message,
// the block a cache marker after it goes on, or nil. The API alternates roles:
// consecutive Tool Results and user turns join one user message, in order.
func (p *anthropicRequest) addMessages(messages []models.Message, names wireNames, facts models.ModelFacts) []anthropicBlock {
	roles := anthropicRoles(messages)
	if facts.MidSystem {
		noticesAsSystem(roles, messages)
	}
	ends := make([]anthropicBlock, len(messages))
	for i, message := range messages {
		blocks := anthropicBlocks(message, names)
		ends[i] = markableEnd(blocks)
		if last := len(p.Messages) - 1; last >= 0 && p.Messages[last].Role == roles[i] {
			p.Messages[last].Content = append(p.Messages[last].Content, blocks...)
		} else {
			p.Messages = append(p.Messages, anthropicMessage{Role: roles[i], Content: blocks})
		}
	}
	return ends
}

// anthropicRoles is the role each Message is sent in. A notice is tagged text in
// a user turn.
func anthropicRoles(messages []models.Message) []string {
	roles := make([]string, len(messages))
	for i, message := range messages {
		roles[i] = anthropicRoleUser
		if message.Role == models.RoleAssistant {
			roles[i] = anthropicRoleAssistant
		}
	}
	return roles
}

// noticesAsSystem gives the role of a system message to the notices that can be
// sent as one. The provider takes a system message only right after a user
// turn, a Tool Result among them, and only as the last message or before an
// assistant turn, and it takes several in a row as one. So a run of notices is
// sent so when the Message before it is the user's or a Tool Result, the
// Message after it is a reply or there is none, and it holds text alone; any
// other notice stays text in the user turn beside it. The answer for a notice
// does not change as Messages are added after the reply that follows it, so
// the bytes already sent stay the same.
func noticesAsSystem(roles []string, messages []models.Message) {
	for start := 0; start < len(messages); start++ {
		end := start
		for end < len(messages) && messages[end].Role == models.RoleNotice {
			end++
		}
		if end > start && takesSystem(messages, start, end) {
			for i := start; i < end; i++ {
				roles[i] = anthropicRoleSystem
			}
		}
		start = end
	}
}

// takesSystem reports whether the run of notices messages[start:end] holds text
// alone and sits where the provider takes a system message.
func takesSystem(messages []models.Message, start, end int) bool {
	if start == 0 || messages[start-1].Role == models.RoleAssistant {
		return false
	}
	if end < len(messages) && messages[end].Role != models.RoleAssistant {
		return false
	}
	return !slices.ContainsFunc(messages[start:end], func(notice models.Message) bool { return len(imagesOf(notice)) > 0 })
}

// anthropicBlocks is the content blocks a Message is sent as. The calls of a
// reply come after its Parts, also one that the provider wrote between two of
// them (models.Message.ToolCalls).
func anthropicBlocks(message models.Message, names wireNames) []anthropicBlock {
	switch message.Role {
	case models.RoleAssistant:
		return append(anthropicContent(message.Parts), anthropicToolUses(message.ToolCalls, names)...)
	case models.RoleToolResult:
		return []anthropicBlock{anthropicToolResult(message)}
	}
	return anthropicContent(message.Parts)
}

// anthropicContent is Parts as blocks: text, images, and thinking as the
// provider sent it.
func anthropicContent(parts []models.ContentPart) []anthropicBlock {
	blocks := make([]anthropicBlock, 0, len(parts))
	for _, part := range parts {
		block := anthropicBlock{"type": "text", "text": part.Text}
		switch part.Kind {
		case models.ContentKindImage:
			block = anthropicBlock{"type": "image", "source": map[string]any{
				"type": "base64", "media_type": part.MIMEType, "data": base64.StdEncoding.EncodeToString(part.Data),
			}}
		case models.ContentKindReasoning:
			block = anthropicBlock{}
			if json.Unmarshal(part.Signature, &block) != nil {
				continue
			}
		}
		blocks = append(blocks, block)
	}
	return blocks
}

// anthropicToolUses is a tool_use block for each Tool Call.
func anthropicToolUses(calls []models.ToolCall, names wireNames) []anthropicBlock {
	blocks := make([]anthropicBlock, 0, len(calls))
	for _, call := range calls {
		blocks = append(blocks, anthropicBlock{"type": "tool_use", "id": string(call.ID), "name": names.of(call.ToolID), "input": json.RawMessage(call.Arguments)})
	}
	return blocks
}

// anthropicToolResult is a Tool Result as one tool_result block: its text alone
// as a string, or, when it holds images, its text and its images as blocks.
func anthropicToolResult(message models.Message) anthropicBlock {
	block := anthropicBlock{"type": "tool_result", "tool_use_id": string(message.ToolResult.CallID), "content": resultText(message)}
	if len(imagesOf(message)) > 0 {
		block["content"] = anthropicContent(message.Parts)
	}
	if resultFailed(message) {
		block["is_error"] = true
	}
	return block
}
