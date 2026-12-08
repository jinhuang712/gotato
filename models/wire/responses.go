package wire

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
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

// responsesItemsPerMessage is the input items a Message is expected to give,
// to size the input list.
const responsesItemsPerMessage = 2

// Responses is the OpenAI Responses wire API. The zero value is the default.
type Responses struct {
	// CacheKeyField names the top-level body field that carries the request's
	// cache key. Empty is "prompt_cache_key", the API's own; "none" sends no
	// field. It must not name a field the request already sends.
	CacheKeyField string
	// Deferred is how the tools a Session loads one by one from its catalog
	// are shown: DeferredFormNative (the default) or DeferredFormList. Native
	// keeps the tool list of the request the same while tools load, so the
	// prompt cache survives a load.
	Deferred DeferredForm
	// ChatGPTPlan shapes each request as ChatGPT plan usage (Sign in with
	// ChatGPT) takes it: the tools go in an additional_tools input item in
	// place of the top-level list, deferred tools take the list form (the
	// plan takes no tool_search), and max_output_tokens, temperature and
	// prompt_cache_options are left out. Instructions go in instructions as
	// always, and store is false and stream true as on every request.
	ChatGPTPlan bool
}

// Validate refuses a CacheKeyField that names a field the request already
// sends, which the cache key would silently replace, and a Deferred form that
// is neither native nor list. New calls it.
func (w Responses) Validate() error {
	if _, err := w.Deferred.native(); err != nil {
		return err
	}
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
	native, err := w.Deferred.native()
	if err != nil {
		return nil, err
	}
	payload, names, err := responsesPayload(call.Model, call.Request, native && !w.ChatGPTPlan)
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
func encodeResponsesRequest(model models.ModelConfig, request models.ModelRequest, native bool) ([]byte, map[string]string, error) {
	payload, names, err := responsesPayload(model, request, native)
	if err != nil {
		return nil, nil, err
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
func responsesPayload(model models.ModelConfig, request models.ModelRequest, native bool) (*responsesRequest, map[string]string, error) {
	names, err := functionNames(request)
	if err != nil {
		return nil, nil, err
	}
	layout := newDeferredLayout(request, deferredMode(native))
	input, err := responsesInput(model, request.Messages, names, layout)
	if err != nil {
		return nil, nil, err
	}

	// Deferred tools, per https://developers.openai.com/api/docs/guides/tools-tool-search
	// (client-executed tool search): a tool_search entry with execution
	// "client" stands for our search function, the other tools are functions,
	// and the catalog's go in with defer_loading true. The Model's search shows
	// as a tool_search_call item, and our answer as a tool_search_output item
	// that lists the functions it loads; a loaded function is injected at the
	// end of the context, so the tool list stays the same.
	tools, err := responsesTools(orderedTools(layout, request), names, layout)
	if err != nil {
		return nil, nil, err
	}

	parallel := true
	payload := responsesRequest{
		Model:             model.Name,
		Store:             false,
		Stream:            true,
		Instructions:      request.SystemInstructions,
		Input:             input,
		Include:           []string{"reasoning.encrypted_content"},
		ToolChoice:        "auto",
		ParallelToolCalls: &parallel,
		Tools:             tools,
	}
	applyResponsesSampling(&payload, model, request.Sampling)
	return &payload, names, nil
}

// responsesInput converts the history into the request's input items.
func responsesInput(model models.ModelConfig, messages []models.Message, names map[string]string, layout *deferredLayout) ([]any, error) {
	input := make([]any, 0, len(messages)*responsesItemsPerMessage)
	start := roundStart(messages)
	for i, message := range messages {
		items, err := convertResponsesMessage(message, names, keepsReasoning(model.Facts.RoundReasoning, i, start), layout)
		if err != nil {
			return nil, err
		}
		input = append(input, items...)
	}
	// A model that reads an image larger than high detail holds is sent each at its own size, which it would otherwise shrink.
	if model.Facts.ImageEdgePixels > responsesHighDetailEdge {
		atOriginalDetail(input)
	}
	return input, nil
}

// responsesHighDetailEdge is the longest edge, in pixels, of an image the API
// reads at high detail, and shrinks a larger one to.
const responsesHighDetailEdge = 2048

// atOriginalDetail marks every image of input, in a user message or in a
// function's output, as one to read at its original detail.
func atOriginalDetail(input []any) {
	for _, item := range input {
		switch v := item.(type) {
		case responsesMessage:
			for _, part := range v.Content {
				setOriginalDetail(part)
			}
		case responsesFunctionOutput:
			parts, _ := v.Output.([]map[string]any)
			for _, part := range parts {
				setOriginalDetail(part)
			}
		}
	}
}

// setOriginalDetail marks part, when it is an input_image, as one to read at
// its original detail.
func setOriginalDetail(part any) {
	if image, ok := part.(map[string]any); ok && image["type"] == "input_image" {
		image["detail"] = "original"
	}
}

// responsesTools encodes the tools in the order they are sent, the search
// tool as a client-executed tool_search when the native form is on.
func responsesTools(ordered []layoutTool, names map[string]string, layout *deferredLayout) ([]any, error) {
	tools := make([]any, 0, len(ordered))
	for _, entry := range ordered {
		tool, err := responsesFunctionTool(names, entry)
		if err != nil {
			return nil, err
		}
		if layout != nil && isSearchToolID(entry.spec.ID) {
			tools = append(tools, responsesToolSearch{Type: "tool_search", Execution: "client", Description: tool.Description, Parameters: tool.Parameters})
			continue
		}
		tools = append(tools, tool)
	}
	return tools, nil
}

// responsesFunctionTool encodes one tool as a function, deferred when the
// layout defers it.
func responsesFunctionTool(names map[string]string, entry layoutTool) (responsesTool, error) {
	name, err := assignFunctionName(names, entry.spec.ID)
	if err != nil {
		return responsesTool{}, err
	}
	parameters, err := toolSchema(entry.spec, `{"type":"object"}`)
	if err != nil {
		return responsesTool{}, err
	}
	return responsesTool{Type: "function", Name: name, Description: entry.spec.Description, Parameters: parameters, DeferLoading: entry.deferred}, nil
}

// applyResponsesSampling sets the request's sampling fields, and asks for the
// cache retention the model states when the API takes it.
func applyResponsesSampling(payload *responsesRequest, model models.ModelConfig, sampling models.Sampling) {
	if sampling.Temperature != nil {
		payload.Temperature = sampling.Temperature
	}
	if sampling.MaxTokens != 0 {
		payload.MaxOutputTokens = sampling.MaxTokens
	}
	if model.Facts.CacheRetention == responsesCacheTTL {
		payload.PromptCacheOptions = &responsesCacheOptions{TTL: "30m"}
	}
	if sampling.ReasoningEffort != "" || sampling.ReasoningSummary != "" {
		summary := sampling.ReasoningSummary
		if summary == "" {
			summary = "auto"
		}
		payload.Reasoning = &responsesReasoning{Effort: sampling.ReasoningEffort, Summary: summary}
	}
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

// convertResponsesMessage turns one Message into the Responses input items it
// stands for: none, one or several.
func convertResponsesMessage(message models.Message, names map[string]string, replay reasoningReplay, native ...*deferredLayout) ([]any, error) {
	var layout *deferredLayout
	if len(native) > 0 {
		layout = native[0]
	}
	switch message.Role {
	case models.RoleUser, models.RoleNotice:
		// A notice (F4.4) is tagged text in a user item.
		content, err := responsesInputContent(message.Parts)
		if err != nil {
			return nil, err
		}
		if len(content) == 0 {
			return nil, nil
		}
		return []any{responsesMessage{Role: "user", Content: content}}, nil
	case models.RoleAssistant:
		return responsesAssistantItems(message, names, replay, layout)
	case models.RoleToolResult:
		return responsesToolResultItems(message, names, layout)
	default:
		return nil, fmt.Errorf("model: unsupported Message role %q", message.Role)
	}
}

// responsesAssistantItems is an assistant Message as output messages,
// reasoning items and function calls, in that order.
func responsesAssistantItems(message models.Message, names map[string]string, replay reasoningReplay, layout *deferredLayout) ([]any, error) {
	items := make([]any, 0, len(message.Parts)+len(message.ToolCalls))
	items, err := appendResponsesAssistantParts(items, message.Parts, replay)
	if err != nil {
		return nil, err
	}
	return appendResponsesCalls(items, message.ToolCalls, names, replay, layout)
}

// appendResponsesAssistantParts adds the Parts of an assistant Message as
// output messages and reasoning items.
func appendResponsesAssistantParts(items []any, parts []models.ContentPart, replay reasoningReplay) ([]any, error) {
	// Adjacent text Parts of one phase are one output message: transcripts
	// saved before Gotato coalesced deltas hold a reply as its fragments.
	var text responsesText
	for _, part := range parts {
		if part.Kind == models.ContentKindReasoning && replay == reasoningDropped {
			continue
		}
		var err error
		if items, err = appendResponsesAssistantPart(items, &text, part); err != nil {
			return nil, err
		}
	}
	return text.flush(items), nil
}

// responsesText is the output message that adjacent text Parts add up to.
type responsesText struct {
	strings.Builder
	phase models.TextPhase
}

// add adds a text Part, after the message before it when that has another
// phase.
func (t *responsesText) add(items []any, part models.ContentPart) []any {
	if part.Phase != t.phase {
		items = t.flush(items)
		t.phase = part.Phase
	}
	t.WriteString(part.Text)
	return items
}

// flush adds the pending text as one output message and empties it.
func (t *responsesText) flush(items []any) []any {
	if t.Len() == 0 {
		return items
	}
	message := responsesOutputMessage{
		Type: "message", Role: "assistant", Status: "completed",
		Content: []any{map[string]any{"type": "output_text", "text": t.String(), "annotations": []any{}}},
	}
	switch t.phase {
	case models.TextPhaseCommentary:
		message.Phase = responsesCommentary
	case models.TextPhaseAnswer:
		message.Phase = responsesFinalAnswer
	}
	t.Reset()
	return append(items, message)
}

// appendResponsesCalls adds the Tool Calls of an assistant Message as
// function calls, and calls to the search tool as tool_search_call items.
func appendResponsesCalls(items []any, calls []models.ToolCall, names map[string]string, replay reasoningReplay, layout *deferredLayout) ([]any, error) {
	for _, call := range calls {
		name, err := assignFunctionName(names, call.ToolID)
		if err != nil {
			return nil, err
		}
		if layout != nil && layout.searchCalls[string(call.ID)] {
			items = append(items, responsesSearchCallItem(call))
			continue
		}
		item := responsesFunctionCallItem(call, name)
		// A call whose reasoning item is left out goes without its item
		// ID too, as a call from another wire API does, so it never
		// names an output its reasoning came with.
		if replay == reasoningDropped {
			item.ID = ""
		}
		items = append(items, item)
	}
	return items, nil
}

// appendResponsesAssistantPart adds one assistant part: text to the pending
// output message, a signed reasoning item after the text before it.
func appendResponsesAssistantPart(items []any, text *responsesText, part models.ContentPart) ([]any, error) {
	switch part.Kind {
	case models.ContentKindReasoning:
		if len(part.Signature) == 0 {
			return items, nil
		}
		var reasoning json.RawMessage
		if err := json.Unmarshal(part.Signature, &reasoning); err != nil {
			return nil, fmt.Errorf("model: assistant reasoning signature is invalid: %w", err)
		}
		return append(text.flush(items), reasoning), nil
	case models.ContentKindText:
		return text.add(items, part), nil
	case models.ContentKindImage, models.ContentKindJSON:
		if len(part.Data) > 0 || part.Text != "" {
			return nil, fmt.Errorf("model: Responses assistant content kind %q is unsupported", part.Kind)
		}
	}
	return items, nil
}

// responsesSearchCallItem replays a call to the search tool as a tool_search_call.
func responsesSearchCallItem(call models.ToolCall) responsesToolSearchCall {
	arguments := string(replayArguments(call.Arguments))
	callID, _ := splitResponsesCallID(string(call.ID))
	return responsesToolSearchCall{Type: "tool_search_call", Execution: "client", CallID: callID, Status: "completed", Arguments: json.RawMessage(arguments)}
}

// responsesFunctionCallItem replays a call as a function_call with its item ID.
func responsesFunctionCallItem(call models.ToolCall, name string) responsesFunctionCall {
	arguments := string(replayArguments(call.Arguments))
	callID, itemID := splitResponsesCallID(string(call.ID))
	// A JSON object is the chat API's extra_content, not an item ID.
	if len(call.Signature) > 0 && !isJSONObject(call.Signature) {
		itemID = string(call.Signature)
	}
	return responsesFunctionCall{Type: "function_call", ID: itemID, CallID: callID, Name: name, Arguments: arguments}
}

// responsesToolResultItems is a tool result as a function_call_output, or, for
// the result of a client-side tool search, as a tool_search_output that lists
// the Tools it loaded.
func responsesToolResultItems(message models.Message, names map[string]string, layout *deferredLayout) ([]any, error) {
	callID := ""
	if message.ToolResult != nil {
		callID, _ = splitResponsesCallID(string(message.ToolResult.CallID))
	}
	if callID == "" {
		return nil, fmt.Errorf("model: Tool result has no Call ID")
	}
	if layout != nil && layout.searchCalls[string(message.ToolResult.CallID)] {
		loaded, err := responsesLoadedTools(message.ToolResult, names, layout)
		if err != nil {
			return nil, err
		}
		return []any{responsesToolSearchOutput{Type: "tool_search_output", Execution: "client", CallID: callID, Status: "completed", Tools: loaded}}, nil
	}
	return []any{responsesFunctionOutput{Type: "function_call_output", CallID: callID, Output: responsesToolOutput(message)}}, nil
}

// responsesToolOutput is a function_call_output's output: a Tool Result's
// text alone as a string, or, when it holds images, its text and its images
// as input_text and input_image items, in the order of its Parts.
func responsesToolOutput(message models.Message) any {
	if len(toolResultImages(message)) == 0 {
		return toolResultOutput(message)
	}
	pieces := toolResultPieces(message)
	output := make([]map[string]any, 0, len(pieces))
	for _, piece := range pieces {
		if piece.Kind == models.ContentKindImage {
			output = append(output, responsesInputImage(piece))
		} else {
			output = append(output, map[string]any{"type": "input_text", "text": piece.Text})
		}
	}
	return output
}

// responsesLoadedTools lists, as deferred function Tools, the Tools a tool
// search result references.
func responsesLoadedTools(result *models.ToolResult, names map[string]string, layout *deferredLayout) ([]responsesTool, error) {
	loaded := []responsesTool{}
	for _, id := range layout.references(result) {
		for _, entry := range layout.tools {
			if entry.spec.ID != id {
				continue
			}
			tool, err := responsesFunctionTool(names, layoutTool{spec: entry.spec, deferred: true})
			if err != nil {
				return nil, err
			}
			loaded = append(loaded, tool)
		}
	}
	return loaded, nil
}

func responsesInputContent(parts []models.ContentPart) ([]any, error) {
	content := make([]any, 0, len(parts))
	for _, part := range parts {
		item, err := responsesInputItem(part)
		if err != nil {
			return nil, err
		}
		if item != nil {
			content = append(content, item)
		}
	}
	return content, nil
}

// responsesInputItem is one user Part as an input item, or nil for a Part
// that sends nothing.
func responsesInputItem(part models.ContentPart) (map[string]any, error) {
	switch part.Kind {
	case models.ContentKindText:
		if part.Text != "" {
			return map[string]any{"type": "input_text", "text": part.Text}, nil
		}
	case models.ContentKindImage:
		if len(part.Data) > 0 {
			return responsesInputImage(part), nil
		}
	case models.ContentKindReasoning, models.ContentKindJSON:
		if part.Text != "" || len(part.Data) > 0 {
			return nil, fmt.Errorf("model: Responses user content kind %q is unsupported", part.Kind)
		}
	}
	return nil, nil
}

// responsesInputImage is an image Part as an input_image with a data URL.
func responsesInputImage(part models.ContentPart) map[string]any {
	return map[string]any{"type": "input_image", "detail": "auto", "image_url": imageDataURL(part)}
}

// splitResponsesCallID reads a call ID as Sessions saved before
// ToolCall.Signature stored it, with the provider's item ID packed after a
// "|". A call ID that has no "|" is returned as it is.
func splitResponsesCallID(id string) (callID, itemID string) {
	if before, after, ok := strings.Cut(id, "|"); ok {
		return before, after
	}
	return id, ""
}

// Responses implements this Extension, which the compiler checks here.
var _ API = Responses{}
