package wire

import (
	"cmp"
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// defaultResponsesCacheKeyField is the Responses API's own field for a prompt
// cache key.
const defaultResponsesCacheKeyField = "prompt_cache_key"

// responsesCacheTTL is the prompt_cache_options.ttl the Responses API keeps a
// cache for by default, from GPT-5.6 on, so asking for it only makes the
// retention explicit. The API's other ttl, 12 hours, is not asked for: a write
// to it costs twice as much.
const responsesCacheTTL = 30 * time.Minute

// Responses is the OpenAI Responses wire API. The zero value is the default.
type Responses struct {
	// CacheKeyField names the top-level body field that carries the request's
	// cache key. Empty is "prompt_cache_key", the API's own; "none" sends no
	// field. It must not name a field the request already sends.
	CacheKeyField string
	// ChatGPTPlan shapes each request as ChatGPT plan usage (Sign in with
	// ChatGPT) takes it: the tools go in an additional_tools input item in
	// place of the top-level list, and max_output_tokens, temperature and
	// prompt_cache_options are left out. Instructions go in instructions as
	// always, and store is false and stream true as on every request.
	ChatGPTPlan bool
}

// Responses implements this Extension.
var _ API = Responses{}

// Validate refuses a CacheKeyField that names a field the request already
// sends, which the cache key would silently replace. New calls it.
func (w Responses) Validate() error {
	return checkCacheKeyField(w.cacheKeyField(), reflect.TypeFor[responsesRequest](), responsesReservedFields)
}

// responsesReservedFields are the top-level fields the request carries besides
// the ones its encoder struct declares.
var responsesReservedFields = []string{"max_tool_calls", "metadata", "text", "truncation", "user"}

func (w Responses) cacheKeyField() string {
	if w.CacheKeyField == "" {
		return defaultResponsesCacheKeyField
	}
	return w.CacheKeyField
}

// Encode implements API. The model's facts steer two things: with
// RoundReasoning the reasoning of an earlier Round is left out of the history,
// and with a CacheRetention of 30 minutes the request asks for it with
// prompt_cache_options. A retention of anything else sends no such field. It sends Sampling's Temperature,
// MaxTokens, ReasoningEffort and ReasoningSummary.
func (w Responses) Encode(call Call) (*Request, error) {
	payload, names, err := responsesPayload(call.Model, call.Request)
	if err != nil {
		return nil, err
	}
	if w.ChatGPTPlan {
		payload.forPlan()
	}
	body, err := marshalResponses(payload)
	if err != nil {
		return nil, err
	}
	return bearerRequest(call, body, w.cacheKeyField(), func() Decoder { return newResponsesDecoder(names) })
}

// encodeResponsesRequest is the JSON body of a call, with the names its
// functions are sent by.
func encodeResponsesRequest(model models.ModelConfig, request models.ModelRequest) ([]byte, toolNames, error) {
	payload, names, err := responsesPayload(model, request)
	if err != nil {
		return nil, toolNames{}, err
	}
	body, err := marshalResponses(payload)
	return body, names, err
}

// marshalResponses is the JSON body of a request.
func marshalResponses(payload *responsesRequest) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("model: encode Responses request: %w", err)
	}
	return body, nil
}

// responsesPayload is the request of a call, with the names its functions
// are sent by.
func responsesPayload(model models.ModelConfig, request models.ModelRequest) (*responsesRequest, toolNames, error) {
	request.Messages = unpackedCallIDs(request.Messages)
	request, names, err := prepared(request, model.Facts, isResponsesReasoning)
	if err != nil {
		return nil, toolNames{}, err
	}
	tools, err := responsesTools(request.Tools, names)
	if err != nil {
		return nil, toolNames{}, err
	}
	payload := &responsesRequest{
		Model:             model.Name,
		Store:             false,
		Stream:            true,
		Instructions:      request.SystemInstructions,
		Input:             responsesItems{names: names, detail: responsesImageDetail(model.Facts)}.of(request.Messages),
		Include:           []string{"reasoning.encrypted_content"},
		ToolChoice:        "auto",
		ParallelToolCalls: new(true),
		Tools:             tools,
		Reasoning:         responsesReasoningOf(request.Sampling),
		Temperature:       request.Sampling.Temperature,
		MaxOutputTokens:   request.Sampling.MaxTokens,
	}
	if model.Facts.CacheRetention == responsesCacheTTL {
		payload.PromptCacheOptions = &responsesCacheOptions{TTL: "30m"}
	}
	return payload, names, nil
}

// responsesReasoningOf is the reasoning setting a Sampling asks for, or nil
// when it asks for none.
func responsesReasoningOf(sampling models.Sampling) *responsesReasoning {
	if sampling.ReasoningEffort == "" && sampling.ReasoningSummary == "" {
		return nil
	}
	return &responsesReasoning{Effort: sampling.ReasoningEffort, Summary: cmp.Or(sampling.ReasoningSummary, "auto")}
}

// responsesTools encodes the tools as functions, in the order given.
func responsesTools(specs []models.ToolSpec, names toolNames) ([]any, error) {
	tools := make([]any, 0, len(specs))
	for _, spec := range specs {
		parameters, err := toolSchema(spec, `{"type":"object"}`)
		if err != nil {
			return nil, err
		}
		tools = append(tools, responsesTool{Type: "function", Name: names.of(spec.ID), Description: spec.Description, Parameters: parameters})
	}
	return tools, nil
}

// forPlan leaves out of the request what ChatGPT plan usage refuses, and
// moves its tools into an additional_tools item at the head of the input.
func (p *responsesRequest) forPlan() {
	p.MaxOutputTokens, p.Temperature, p.PromptCacheOptions = 0, nil, nil
	p.ToolChoice, p.ParallelToolCalls = "", nil
	if len(p.Tools) > 0 {
		head := responsesAdditionalTools{Type: "additional_tools", Role: "developer", Tools: p.Tools}
		p.Input = append([]any{head}, p.Input...)
		p.Tools = nil
	}
}
