package wiretest

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
)

// OpenAI Responses, from https://developers.openai.com/api/reference/resources/responses
// and the streaming guide. The documentation names the events and the usage
// fields; the error bodies and the item-pairing errors are as the API returns
// them.

// responsesWire is one request of the Responses API.
type responsesWire struct {
	openAIWire
	responsesRequest

	// items are the input items, when the input is a list.
	items []map[string]any
}

type responsesRequest struct {
	Model           string          `json:"model"`
	Input           json.RawMessage `json:"input"`
	Stream          bool            `json:"stream"`
	Store           *bool           `json:"store"`
	Include         []string        `json:"include"`
	MaxOutputTokens int             `json:"max_output_tokens"`
	Tools           []struct {
		Type       string         `json:"type"`
		Name       string         `json:"name"`
		Parameters map[string]any `json:"parameters"`
	} `json:"tools"`
}

func (*responsesWire) api() string { return APIResponses }

func (*responsesWire) tooManyOutputTokens(asked, limit int) *apiError {
	return openAIErr(http.StatusBadRequest,
		fmt.Sprintf("Invalid 'max_output_tokens': integer above maximum value. Expected a value <= %d, but got %d instead.", limit, asked),
		"max_output_tokens", "integer_above_max_value")
}

func (*responsesWire) tooLong(_, _ int) *apiError {
	return openAIErr(http.StatusBadRequest, "Your input exceeds the context window of this model. Please adjust your input and try again.", "input", "context_length_exceeded")
}

func (r *responsesWire) parse(request *Request) (*parsed, *apiError) {
	if err := json.Unmarshal(request.Body, &r.responsesRequest); err != nil {
		return nil, r.invalid("We could not parse the JSON body of your request.")
	}
	p := &parsed{model: r.Model, stream: r.Stream, maxOutput: r.MaxOutputTokens}
	for _, t := range r.Tools {
		if t.Type == "function" && t.Name != "" {
			p.tools = append(p.tools, toolDef{name: t.Name, schema: t.Parameters})
		}
	}
	var text string
	if json.Unmarshal(r.Input, &text) == nil {
		p.events = append(p.events, event{text: text})
		return p, nil
	}
	if err := json.Unmarshal(r.Input, &r.items); err != nil {
		return nil, openAIErr(http.StatusBadRequest, "Invalid type for 'input': expected one of a string or array of input items.", "input", "invalid_type")
	}
	items := &responsesItems{p: p, calls: map[string]bool{}, outputs: map[string]bool{}}
	for i, it := range r.items {
		if e := items.item(i, it); e != nil {
			return nil, e
		}
	}
	if e := items.unanswered(); e != nil {
		return nil, e
	}
	for i := range r.items {
		if e := checkReasoningFollowed(r.items, i); e != nil {
			return nil, e
		}
	}
	return p, nil
}

// responsesItems reads the input items of a Responses request into events,
// and pairs each call with its output.
type responsesItems struct {
	p *parsed
	// calls and outputs hold the call_ids seen.
	calls, outputs map[string]bool
	seenOther      bool
}

// itemKind returns an item's type, "message" for an item with a role and no
// type, and its role.
func itemKind(it map[string]any) (kind, role string) {
	kind, _ = it["type"].(string)
	role, _ = it["role"].(string)
	if kind == "" && role != "" {
		kind = "message"
	}
	return kind, role
}

// item reads input item i.
func (r *responsesItems) item(i int, it map[string]any) *apiError {
	kind, role := itemKind(it)
	var e *apiError
	switch kind {
	case "message":
		switch role {
		case "developer", "system":
			if r.seenOther {
				r.p.midSystem = append(r.p.midSystem, i)
			}
			return nil
		case "user":
			r.p.events = append(r.p.events, event{text: responsesText(it["content"])})
		}
	case "function_call":
		id, _ := it["call_id"].(string)
		r.calls[id] = true
	case "function_call_output":
		e = r.callOutput(it)
	}
	r.seenOther = true
	return e
}

// callOutput reads a function_call_output item.
func (r *responsesItems) callOutput(it map[string]any) *apiError {
	id, _ := it["call_id"].(string)
	r.outputs[id] = true
	if !r.calls[id] {
		return openAIErr(http.StatusBadRequest, "No tool call found for function call output with call_id "+id+".", "input", "")
	}
	out, _ := it["output"].(string)
	r.p.events = append(r.p.events, event{toolResult: true, text: out})
	return nil
}

// unanswered refuses a function call with no output.
func (r *responsesItems) unanswered() *apiError {
	for _, id := range slices.Sorted(maps.Keys(r.calls)) {
		if !r.outputs[id] {
			return openAIErr(http.StatusBadRequest, "No tool output found for function call "+id+".", "input", "")
		}
	}
	return nil
}

func responsesText(content any) string {
	switch c := content.(type) {
	case string:
		return c
	case []any:
		var parts []string
		for _, b := range c {
			if m, ok := b.(map[string]any); ok {
				if s, ok := m["text"].(string); ok {
					parts = append(parts, s)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

// encrypted is the encrypted_content of a reasoning item: opaque to the
// client, and valid only for the item it came with.
func encrypted(id string) string {
	return "fake-enc:" + digest("fake-enc/"+id, signatureBytes)
}

// validateReasoning applies what the API requires of reasoning items: a
// function call that came with one is sent with it, and its encrypted content
// is as it was received.
func (r *responsesWire) validateReasoning() *apiError {
	seen := map[string]bool{}
	for _, it := range r.items {
		kind, _ := it["type"].(string)
		id, _ := it["id"].(string)
		var e *apiError
		switch kind {
		case "reasoning":
			e = checkEncrypted(it, id)
			seen[id] = true
		case "function_call":
			e = checkCallReasoning(id, seen)
		}
		if e != nil {
			return e
		}
	}
	return nil
}

// checkEncrypted refuses a reasoning item whose encrypted content is not as it
// was received.
func checkEncrypted(it map[string]any, id string) *apiError {
	if enc, ok := it["encrypted_content"].(string); ok && enc != encrypted(id) {
		return openAIErr(http.StatusBadRequest, fmt.Sprintf("The encrypted content for item %s could not be verified. "+
			"Reason: Encrypted content could not be decrypted or parsed.", id), "", "invalid_encrypted_content")
	}
	return nil
}

// checkReasoningFollowed refuses item i when it is reasoning and the output it
// came with, a message of the model or a function call, does not follow it.
func checkReasoningFollowed(items []map[string]any, i int) *apiError {
	if kind, _ := itemKind(items[i]); kind != "reasoning" {
		return nil
	}
	next, role := "", ""
	if i+1 < len(items) {
		next, role = itemKind(items[i+1])
	}
	if next != "function_call" && (next != "message" || role != "assistant") {
		id, _ := items[i]["id"].(string)
		return openAIErr(http.StatusBadRequest, fmt.Sprintf("Item '%s' of type 'reasoning' was provided without its required following item.", id), "input", "")
	}
	return nil
}

// checkCallReasoning refuses a function call that came with a reasoning item
// (its id ends in "r") when that item was not sent before it.
func checkCallReasoning(id string, seen map[string]bool) *apiError {
	rest, ok := strings.CutPrefix(id, "fc_")
	if !ok || !strings.HasSuffix(id, "r") {
		return nil
	}
	want := "rs_" + strings.TrimSuffix(rest, "r")
	if !seen[want] {
		return openAIErr(http.StatusBadRequest, fmt.Sprintf("Item '%s' of type 'function_call' was provided without its required 'reasoning' item: '%s'.", id, want), "input", "")
	}
	return nil
}
