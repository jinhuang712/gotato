package wiretest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// Anthropic Messages, from https://platform.claude.com/docs/en/api/messages,
// .../build-with-claude/streaming, .../api/errors,
// .../build-with-claude/mid-conversation-system-messages and
// .../build-with-claude/thinking.

// midSystemModels are the models that take a system message in the middle of
// the conversation (the mid-conversation system messages page). Sonnet 5 is
// not one by that page, though the provider took one from it on 2026-12-08.
var midSystemModels = []string{"claude-fable-5-2", "claude-mythos-5-2", "claude-fable-5-1", "claude-mythos-5-1", "claude-fable-5", "claude-mythos-5",
	"claude-opus-5-5", "claude-opus-4-8", "claude-opus-5", "claude-sonnet-5-5", "claude-haiku-5-5"}

// datedSnapshot is what follows a model's name in the name of a snapshot of it.
var datedSnapshot = regexp.MustCompile(`^-[0-9]{8}$`)

func takesMidSystem(model string) bool {
	return slices.ContainsFunc(midSystemModels, func(name string) bool {
		rest, ok := strings.CutPrefix(model, name)
		return ok && (rest == "" || datedSnapshot.MatchString(rest))
	})
}

func (a *anthropicWire) parse(request *Request) (*parsed, *apiError) {
	if err := json.Unmarshal(request.Body, &a.anthropicRequest); err != nil {
		return nil, a.invalid("Request body is not valid JSON: " + err.Error())
	}
	a.raw = request.JSON
	for _, check := range []func(http.Header) *apiError{a.checkRequest, a.decodeBlocks, a.checkContent, a.checkToolLoop, a.checkMidSystem} {
		if e := check(request.Header); e != nil {
			return nil, e
		}
	}
	p := &parsed{model: a.Model, stream: a.Stream, maxOutput: *a.MaxTokens, events: a.events()}
	for _, t := range a.Tools {
		p.tools = append(p.tools, toolDef{name: t.Name, schema: t.InputSchema})
	}
	for i, m := range a.Messages {
		if m.Role == "system" {
			p.midSystem = append(p.midSystem, i)
		}
	}
	return p, nil
}

// checkRequest refuses a request that lacks a required field, opens with a
// message that is not the user's, or asks for block_binding without its beta.
func (a *anthropicWire) checkRequest(h http.Header) *apiError {
	if a.MaxTokens == nil {
		return a.invalid("max_tokens: Field required")
	}
	if len(a.Messages) == 0 {
		return a.invalid("messages: at least one message is required")
	}
	if a.Messages[0].Role != "user" {
		return a.invalid(`messages: first message must use the "user" role`)
	}
	if a.Thinking != nil && a.Thinking.BlockBinding != nil && !strings.Contains(h.Get("anthropic-beta"), betaBinding) {
		return a.invalid("thinking.block_binding: Extra inputs are not permitted")
	}
	return nil
}

// decodeBlocks checks each message's role and decodes its content blocks.
func (a *anthropicWire) decodeBlocks(http.Header) *apiError {
	a.blocks = make([][]map[string]any, len(a.Messages))
	for i, m := range a.Messages {
		switch m.Role {
		case "user", "assistant", "system":
		default:
			return a.invalid(fmt.Sprintf("messages.%d.role: Input should be 'user' or 'assistant'", i))
		}
		blocks, err := contentBlocks(m.Content)
		if err != nil {
			return a.invalid(fmt.Sprintf("messages.%d.content: %s", i, err))
		}
		a.blocks[i] = blocks
	}
	return nil
}

// checkContent refuses a text of white space alone, wherever it stands, and a
// reply that ends in thinking.
func (a *anthropicWire) checkContent(http.Header) *apiError {
	for i, m := range a.Messages {
		if holdsBlankText(a.blocks[i]) {
			return a.invalid("messages: text content blocks must contain non-whitespace text")
		}
		if last := len(a.blocks[i]) - 1; m.Role == "assistant" && last >= 0 && isThinking(a.blocks[i][last]) {
			return a.invalid(fmt.Sprintf("messages.%d: The final block in an assistant message cannot be `%v`.", i, a.blocks[i][last]["type"]))
		}
	}
	return nil
}

// holdsBlankText reports whether one of blocks, or a block in a tool_result
// among them, is a text of white space alone.
func holdsBlankText(blocks []map[string]any) bool { return slices.ContainsFunc(blocks, isBlank) }

// isBlank is holdsBlankText for one block.
func isBlank(block map[string]any) bool {
	if text, isText := block["text"].(string); isText && strings.TrimSpace(text) == "" {
		return true
	}
	inner, _ := block["content"].([]any)
	return slices.ContainsFunc(inner, func(v any) bool {
		block, isBlock := v.(map[string]any)
		return isBlock && isBlank(block)
	})
}

// blockIDs returns the field of each block of the kind, "" where it is
// missing.
func blockIDs(blocks []map[string]any, kind, field string) []string {
	var ids []string
	for _, b := range blocks {
		if b["type"] == kind {
			id, _ := b[field].(string)
			ids = append(ids, id)
		}
	}
	return ids
}

// checkToolLoop refuses a malformed tool loop: each tool_use is answered by a
// tool_result in the next message, and each tool_result answers a tool_use of
// the previous one.
func (a *anthropicWire) checkToolLoop(http.Header) *apiError {
	for i, m := range a.Messages {
		var e *apiError
		switch m.Role {
		case "assistant":
			e = a.checkUsesAnswered(i)
		case "user":
			e = a.checkResultsAnswer(i)
		}
		if e != nil {
			return e
		}
	}
	return nil
}

// checkUsesAnswered refuses an assistant message i whose tool_use blocks have
// no tool_result in the next message that is not a system message.
func (a *anthropicWire) checkUsesAnswered(i int) *apiError {
	answered := map[string]bool{}
	next := i + 1
	for next < len(a.Messages) && a.Messages[next].Role == "system" {
		next++
	}
	if next < len(a.Messages) {
		for _, id := range blockIDs(a.blocks[next], "tool_result", "tool_use_id") {
			answered[id] = true
		}
	}
	var missing []string
	for _, id := range blockIDs(a.blocks[i], "tool_use", "id") {
		if !answered[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		return a.invalid(fmt.Sprintf("messages.%d: `tool_use` ids were found without `tool_result` blocks immediately after: %s. "+
			"Each `tool_use` block must have a corresponding `tool_result` block in the next message.", i, strings.Join(missing, ", ")))
	}
	return nil
}

// checkResultsAnswer refuses a user message i with a tool_result that answers
// no tool_use of the previous message that is not a system message.
func (a *anthropicWire) checkResultsAnswer(i int) *apiError {
	prev := map[string]bool{}
	j := i - 1
	for j >= 0 && a.Messages[j].Role == "system" {
		j--
	}
	if j >= 0 && a.Messages[j].Role == "assistant" {
		for _, id := range blockIDs(a.blocks[j], "tool_use", "id") {
			prev[id] = true
		}
	}
	for _, id := range blockIDs(a.blocks[i], "tool_result", "tool_use_id") {
		if !prev[id] {
			return a.invalid(fmt.Sprintf("messages.%d.content.0: unexpected `tool_use_id` found in `tool_result` blocks: %s. "+
				"Each `tool_result` block must have a corresponding `tool_use` block in the previous message.", i, id))
		}
	}
	return nil
}

// checkMidSystem refuses a system message in the middle that the model does
// not take or that breaks the placement rules.
func (a *anthropicWire) checkMidSystem(http.Header) *apiError {
	for i, m := range a.Messages {
		if m.Role != "system" {
			continue
		}
		if e := a.checkSystemAt(i); e != nil {
			return e
		}
	}
	return nil
}

// checkSystemAt refuses the system message i when the model does not take
// one, it holds a block that is not text, or it is out of place.
func (a *anthropicWire) checkSystemAt(i int) *apiError {
	if !takesMidSystem(a.Model) {
		return a.invalid(fmt.Sprintf("messages.%d.role: Input should be 'user' or 'assistant'", i))
	}
	for _, b := range a.blocks[i] {
		if b["type"] != "text" {
			return a.invalid(fmt.Sprintf("messages.%d.content: a system message holds text blocks only", i))
		}
	}
	afterUser := i > 0 && (a.Messages[i-1].Role == "user" || a.Messages[i-1].Role == "system")
	beforeAssistant := i == len(a.Messages)-1 || a.Messages[i+1].Role == "assistant" || a.Messages[i+1].Role == "system"
	if !afterUser || !beforeAssistant {
		return a.invalid(fmt.Sprintf("messages.%d: a system message must immediately follow a user turn, and must be the last message or be followed by an assistant turn", i))
	}
	return nil
}

// events is what every message that is not a system message tells the model.
func (a *anthropicWire) events() []event {
	var events []event
	for i, m := range a.Messages {
		if m.Role == "system" {
			continue
		}
		for _, b := range a.blocks[i] {
			switch {
			case b["type"] == "text" && m.Role == "user":
				text, _ := b["text"].(string)
				events = append(events, event{text: text})
			case b["type"] == "tool_result":
				events = append(events, event{toolResult: true, text: toolResultText(b["content"])})
			}
		}
	}
	return events
}

// toolResultText is the text of a tool_result's content, a string or a list of
// blocks.
func toolResultText(content any) string {
	switch c := content.(type) {
	case string:
		return c
	case []any:
		var parts []string
		for _, b := range c {
			if m, ok := b.(map[string]any); ok && m["type"] == "text" {
				s, _ := m["text"].(string)
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}
