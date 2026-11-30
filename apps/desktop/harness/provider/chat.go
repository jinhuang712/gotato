package provider

import (
	"encoding/json"
	"fmt"

	"github.com/jinhuang712/gotato/model"
)

// effortField is the body field a Chat Completions server reads an effort
// from.
const effortField = "reasoning_effort"

// chatWithEffort is the Chat Completions wire, sending the effort as the
// reasoning_effort field most compatible servers take.
//
// [WORKAROUND] the runtime's Chat Completions wire refuses a request with an
// effort; this wire can go once it sends one itself.
type chatWithEffort struct{ model.ChatCompletions }

// Encode implements model.WireAPI: it encodes the call with no effort, then
// adds the effort to the body.
func (w chatWithEffort) Encode(call model.Call) (*model.Request, error) {
	effort := call.Request.Sampling.ReasoningEffort
	if effort == "" {
		effort = call.Model.Sampling.ReasoningEffort
	}
	call.Request.Sampling.ReasoningEffort, call.Model.Sampling.ReasoningEffort = "", ""
	request, err := w.ChatCompletions.Encode(call)
	if err != nil || effort == "" {
		return request, err
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(request.Body, &body); err != nil {
		return nil, fmt.Errorf("provider: add the effort to the request: %w", err)
	}
	body[effortField], err = json.Marshal(effort)
	if err != nil {
		return nil, fmt.Errorf("provider: add the effort to the request: %w", err)
	}
	if request.Body, err = json.Marshal(body); err != nil {
		return nil, fmt.Errorf("provider: add the effort to the request: %w", err)
	}
	return request, nil
}
