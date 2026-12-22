package wiretest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// OpenAI Responses, from https://developers.openai.com/api/reference/resources/responses
// and the streaming guide. The documentation names the events and the usage
// fields; the error bodies and the item-pairing errors are as the API returns
// them (see the report of the change that added this package).

type responsesWire struct{ openAIWire }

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

	items []map[string]any
}

func (responsesWire) api() string { return APIResponses }

func (responsesWire) authorize(h http.Header) *apiError { return openAIAuthorize(h) }

func (responsesWire) tooManyOutputTokens(p *parsed, limit int) *apiError {
	return openAIErr(http.StatusBadRequest,
		fmt.Sprintf("Invalid 'max_output_tokens': integer above maximum value. Expected a value <= %d, but got %d instead.", limit, p.maxOutput),
		"max_output_tokens", "integer_above_max_value")
}

func (responsesWire) tooLong(_, _ int) *apiError {
	return openAIErr(http.StatusBadRequest, "Your input exceeds the context window of this model. Please adjust your input and try again.", "input", "context_length_exceeded")
}

func (r responsesWire) parse(_ *Server, body []byte, h http.Header) (*parsed, *apiError) {
	var req responsesRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, r.invalid("We could not parse the JSON body of your request.")
	}
	var raw map[string]any
	_ = json.Unmarshal(body, &raw)
	p := &parsed{model: req.Model, stream: req.Stream, maxOutput: req.MaxOutputTokens, store: req.Store, include: req.Include, header: h, raw: raw, responses: &req, body: body}
	for _, t := range req.Tools {
		if t.Type == "function" && t.Name != "" {
			p.tools = append(p.tools, toolDef{name: t.Name, schema: t.Parameters})
		}
	}
	var text string
	if json.Unmarshal(req.Input, &text) == nil {
		p.events = append(p.events, event{text: text})
		return p, nil
	}
	if err := json.Unmarshal(req.Input, &req.items); err != nil {
		return nil, openAIErr(http.StatusBadRequest, "Invalid type for 'input': expected one of a string or array of input items.", "input", "invalid_type")
	}
	rd := &responsesItems{p: p, calls: map[string]bool{}, outputs: map[string]bool{}}
	for i, it := range req.items {
		if e := rd.item(i, it); e != nil {
			return nil, e
		}
	}
	if e := rd.unanswered(); e != nil {
		return nil, e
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
	for id := range r.calls {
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
	sum := sha256.Sum256([]byte("fake-enc/" + id))
	return "fake-enc:" + hex.EncodeToString(sum[:12])
}

// validateReasoning applies the pairing the API requires of reasoning items:
// a function call that came with a reasoning item is sent with it, a
// reasoning item is followed by the output it came with, and its encrypted
// content is as it was received.
func (r responsesWire) validateReasoning(p *parsed) *apiError {
	items := p.responses.items
	seen := map[string]bool{}
	for i, it := range items {
		kind, _ := it["type"].(string)
		id, _ := it["id"].(string)
		var e *apiError
		switch kind {
		case "reasoning":
			e = checkReasoningItem(items, i, id)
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

// checkReasoningItem refuses the reasoning item i when its encrypted content
// is not as it was received, or no output item follows it.
func checkReasoningItem(items []map[string]any, i int, id string) *apiError {
	if enc, ok := items[i]["encrypted_content"].(string); ok && enc != encrypted(id) {
		return openAIErr(http.StatusBadRequest, fmt.Sprintf("The encrypted content for item %s could not be verified. Reason: Encrypted content could not be decrypted or parsed.", id), "", "invalid_encrypted_content")
	}
	next := ""
	if i+1 < len(items) {
		next, _ = items[i+1]["type"].(string)
	}
	if next != "function_call" && next != "message" {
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
