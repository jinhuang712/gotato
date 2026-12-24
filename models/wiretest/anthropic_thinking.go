package wiretest

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// stripCache removes cache_control, which marks a prefix and is not part of
// it.
func stripCache(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			if k != "cache_control" {
				out[k] = stripCache(x)
			}
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = stripCache(x)
		}
		return out
	}
	return v
}

// prefixHash identifies what precedes block j of message i: the system
// prompt, the tools, the messages before i, and the blocks before j.
func prefixHash(raw map[string]any, i, j int) string {
	messages, _ := raw["messages"].([]any)
	prefix := []any{stripCache(raw["system"]), stripCache(raw["tools"])}
	if i <= len(messages) {
		prefix = append(prefix, stripCache(messages[:i]))
	}
	within := []any{}
	if i < len(messages) {
		if m, ok := messages[i].(map[string]any); ok {
			if blocks, ok := m["content"].([]any); ok && j <= len(blocks) {
				within = blocks[:j]
			}
		}
	}
	prefix = append(prefix, stripCache(within))
	b, _ := json.Marshal(prefix)
	return digest(string(b), idBytes)
}

// anthropicSignature is the signature of a thinking block: bound to its prefix
// and to its text, and opaque to the client.
func anthropicSignature(prefix, thinking string) string {
	return base64.StdEncoding.EncodeToString([]byte("fakesig." + prefix + "." + digest(thinking, idBytes)))
}

// validateReasoning applies what Anthropic requires of thinking blocks in the
// latest assistant message (the errors and thinking pages): a final assistant
// message that calls a tool starts with a thinking block, the block is as it
// was received, and it was written under the same prefix.
func (a *anthropicWire) validateReasoning() *apiError {
	last := a.lastAssistant()
	if last < 0 {
		return nil
	}
	dropped, e := a.checkThinkingBlocks(last)
	if e != nil {
		return e
	}
	blocks := a.blocks[last]
	if len(blockIDs(blocks, "tool_use", "id")) == 0 || dropped || startsWithThinking(blocks) {
		return nil
	}
	return a.invalid(fmt.Sprintf("messages.%d.content.0.type: Expected `thinking` or `redacted_thinking`, but found `%v`. "+
		"When `thinking` is enabled, a final `assistant` message must start with a thinking block "+
		"(preceding the lastmost set of `tool_use` and `tool_result` blocks). "+
		"We recommend you include thinking blocks from previous turns. To avoid this requirement, disable `thinking`. "+
		"Please consult our documentation at https://docs.claude.com/en/docs/build-with-claude/extended-thinking", last, firstType(blocks)))
}

// checkThinkingBlocks checks every thinking block of message last, and reports
// whether one written under another prefix was dropped, as the request asks.
func (a *anthropicWire) checkThinkingBlocks(last int) (dropped bool, refusal *apiError) {
	for j, b := range a.blocks[last] {
		if b["type"] != "thinking" {
			continue
		}
		mismatch, e := a.checkThinking(last, j, b)
		if e != nil {
			return false, e
		}
		if mismatch && !a.dropsMismatch() {
			return false, a.invalid(fmt.Sprintf("messages.%d.content.%d: Invalid `signature` in `thinking` block. The block is bound to a different conversation. "+
				"Remove the block, or set `thinking.block_binding.prefix_mismatch_behavior` to \"drop_block\".", last, j))
		}
		dropped = dropped || mismatch
	}
	return dropped, nil
}

// lastAssistant returns the index of the last assistant message, or -1.
func (a *anthropicWire) lastAssistant() int {
	for i, m := range slices.Backward(a.Messages) {
		if m.Role == "assistant" {
			return i
		}
	}
	return -1
}

// dropsMismatch reports whether the request asks to drop a thinking block
// bound to another prefix (block_binding with drop_block).
func (a *anthropicWire) dropsMismatch() bool {
	return a.Thinking != nil && a.Thinking.BlockBinding != nil && a.Thinking.BlockBinding.PrefixMismatchBehavior == "drop_block"
}

// checkThinking refuses thinking block j of message i when its signature is
// not the fake's or its text is not as signed, and reports whether it was
// written under another prefix.
func (a *anthropicWire) checkThinking(i, j int, b map[string]any) (bool, *apiError) {
	sig, _ := b["signature"].(string)
	text, _ := b["thinking"].(string)
	decoded, err := base64.StdEncoding.DecodeString(sig)
	parts := strings.Split(string(decoded), ".")
	if err != nil || len(parts) != 3 || parts[0] != "fakesig" {
		return false, a.invalid(fmt.Sprintf("messages.%d.content.%d: Invalid `signature` in `thinking` block", i, j))
	}
	if parts[2] != digest(text, idBytes) {
		return false, a.invalid(fmt.Sprintf("messages.%d.content.%d: `thinking` or `redacted_thinking` blocks in the latest assistant message cannot be modified. "+
			"These blocks must remain as they were in the original response.", i, j))
	}
	return parts[1] != prefixHash(a.raw, i, j), nil
}

// startsWithThinking reports whether the first block is a thinking block.
func startsWithThinking(blocks []map[string]any) bool {
	return len(blocks) > 0 && isThinking(blocks[0])
}

func isThinking(block map[string]any) bool {
	return block["type"] == "thinking" || block["type"] == "redacted_thinking"
}

func firstType(blocks []map[string]any) any {
	if len(blocks) == 0 {
		return "none"
	}
	return blocks[0]["type"]
}

// requestPrefix is the prefix a thinking block is written under: the whole
// request.
func requestPrefix(raw map[string]any) string {
	messages, _ := raw["messages"].([]any)
	return prefixHash(raw, len(messages), 0)
}
