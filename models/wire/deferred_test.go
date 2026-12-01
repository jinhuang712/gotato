package wire

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

var (
	searchSpec = models.ToolSpec{ID: models.SearchToolName, Description: "the catalog", InputSchema: []byte(`{"type":"object","properties":{"names":{"type":"array","items":{"type":"string"}}}}`)}
	lookupSpec = models.ToolSpec{ID: "orders.lookup", Description: "Look up an order", InputSchema: []byte(`{"type":"object"}`)}
	refundSpec = models.ToolSpec{ID: "orders.refund", Description: "Refund an order", InputSchema: []byte(`{"type":"object"}`)}
)

// loadingTurns returns the requests of two consecutive Turns, the second after
// the Model loaded orders.lookup with search_tools, as a Session builds them.
func loadingTurns() (first, second models.ModelRequest) {
	first = models.ModelRequest{
		Messages:      []models.Message{models.UserMessage("find order 7")},
		Tools:         []models.ToolSpec{searchSpec},
		UnloadedTools: []models.ToolSpec{lookupSpec, refundSpec},
		CacheBreakpoints: []models.CacheBreakpoint{
			{After: models.CacheAnchorAfterTools}, {After: models.CacheAnchorAfterMessage, Index: 0},
		},
	}
	call := models.AssistantMessage("")
	call.ToolCalls = []models.ToolCall{{ID: "call_1", ToolID: models.SearchToolName, Arguments: []byte(`{"names":["orders.lookup"]}`)}}
	result := models.Message{
		Role:  models.RoleToolResult,
		Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "Loaded: orders.lookup."}},
		ToolResult: &models.ToolResult{
			CallID: "call_1", Status: models.ToolResultStatusOK, LoadedTools: []string{"orders.lookup"},
		},
	}
	second = models.ModelRequest{
		Messages:      []models.Message{models.UserMessage("find order 7"), call, result},
		Tools:         []models.ToolSpec{lookupSpec, searchSpec},
		LoadedTools:   []string{"orders.lookup"},
		UnloadedTools: []models.ToolSpec{refundSpec},
		CacheBreakpoints: []models.CacheBreakpoint{
			{After: models.CacheAnchorAfterTools}, {After: models.CacheAnchorAfterMessage, Index: 2},
		},
	}
	return first, second
}

type bodyEncoder func(*Client, models.ModelRequest) ([]byte, error)

// encodersByAPI encode a request through the Client's own wire, as Stream does
// before it sends.
func encodersByAPI() map[apiKind]bodyEncoder {
	encode := func(c *Client, r models.ModelRequest) ([]byte, error) {
		encoded, err := c.wire.Encode(Call{Model: c.Config(), Request: r, APIKey: "k", Header: http.Header{}})
		if err != nil {
			return nil, err
		}
		return encoded.Body, nil
	}
	return map[apiKind]bodyEncoder{APIAnthropicMessages: encode, APIResponses: encode, APIChatCompletions: encode}
}

// deferredWire is the wire for an API with a Deferred form. Chat Completions
// has no such setting: it has only the list form.
func deferredWire(api apiKind, form DeferredForm) API {
	switch api {
	case APIResponses:
		return Responses{Deferred: form}
	case APIAnthropicMessages:
		return AnthropicMessages{Deferred: form}
	}
	return ChatCompletions{}
}

func rawTools(t *testing.T, body []byte) []byte {
	t.Helper()
	var envelope struct {
		Tools json.RawMessage `json:"tools"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatal(err)
	}
	return envelope.Tools
}

func newDeferredClient(t *testing.T, api apiKind, form DeferredForm) *Client {
	t.Helper()
	return newClientFor(t, deferredWire(api, form), "https://gw.example.com"+endpointPaths[api], modelOf(models.ModelFacts{}))
}

// A deferred Tool whose InputSchema is not JSON is refused by every encoder,
// the Responses one included, and is not sent with a substitute schema.
func TestDeferredToolWithInvalidSchemaIsRefused(t *testing.T) {
	for api, encode := range encodersByAPI() {
		_, second := loadingTurns()
		bad := lookupSpec
		bad.InputSchema = []byte(`{not json`)
		second.Tools = []models.ToolSpec{bad, searchSpec}
		client := newDeferredClient(t, api, DeferredFormNative)
		if _, err := encode(client, second); err == nil || !strings.Contains(err.Error(), "invalid InputSchema") {
			t.Errorf("%s: err = %v, want an invalid InputSchema refusal", api, err)
		}
	}
}

// A load changes the tool list of the list form, and leaves it byte for byte
// the same in the native form (O3).
func TestEachWireAPIKeepsTheToolListWhileAToolLoads(t *testing.T) {
	first, second := loadingTurns()
	for api, encode := range encodersByAPI() {
		for _, form := range []DeferredForm{DeferredFormNative, DeferredFormList, ""} {
			client := newDeferredClient(t, api, form)
			a, err := encode(client, first)
			if err != nil {
				t.Fatal(err)
			}
			b, err := encode(client, second)
			if err != nil {
				t.Fatal(err)
			}
			same := bytes.Equal(rawTools(t, a), rawTools(t, b))
			// Chat Completions has only the list form, whatever the setting.
			if want := api != APIChatCompletions && form != DeferredFormList; same != want {
				t.Errorf("%s with %q: tool list unchanged = %v, want %v\n%s\n%s", api, form, same, want, rawTools(t, a), rawTools(t, b))
			}
		}
	}
}

func TestDeferredToolsDefaultsPerWireAPI(t *testing.T) {
	// Chat Completions has no Deferred setting: it has only the list form.
	cases := []struct {
		form   DeferredForm
		native bool
	}{
		{"", true},
		{"native", true},
		{"list", false},
	}
	for _, c := range cases {
		for _, api := range []apiKind{APIAnthropicMessages, APIResponses} {
			native, err := deferredForm(deferredWire(api, c.form))
			if err != nil || native != c.native {
				t.Errorf("%s with %q: native = %v, err = %v, want %v", api, c.form, native, err, c.native)
			}
		}
	}
	for _, api := range []apiKind{APIAnthropicMessages, APIResponses} {
		if _, err := New(deferredWire(api, "hosted"), Connection{Endpoint: "https://gw.example.com" + endpointPaths[api]}, modelOf(models.ModelFacts{})); err == nil {
			t.Fatalf("%s: an unknown form must be refused", api)
		}
	}
}

func deferredForm(wire API) (bool, error) {
	switch w := wire.(type) {
	case Responses:
		return w.Deferred.native()
	case AnthropicMessages:
		return w.Deferred.native()
	}
	return false, nil
}

func TestAnthropicNativeFormDefersTheCatalogAndReferencesALoad(t *testing.T) {
	_, second := loadingTurns()
	client := newDeferredClient(t, APIAnthropicMessages, "")
	body, err := encodersByAPI()[APIAnthropicMessages](client, second)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Tools []struct {
			Name         string         `json:"name"`
			DeferLoading bool           `json:"defer_loading"`
			CacheControl map[string]any `json:"cache_control"`
		} `json:"tools"`
		Messages []struct {
			Content []struct {
				Type    string `json:"type"`
				Content []struct {
					Type     string `json:"type"`
					ToolName string `json:"tool_name"`
				} `json:"content"`
			} `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range payload.Tools {
		label := tool.Name
		if tool.DeferLoading {
			label += "*"
		}
		if tool.CacheControl != nil {
			label += "^"
		}
		names = append(names, label)
	}
	if got := strings.Join(names, " "); got != "search_tools^ orders_lookup* orders_refund*" {
		t.Fatalf("tools = %s", got)
	}
	last := payload.Messages[len(payload.Messages)-1].Content[0]
	if last.Type != "tool_result" || len(last.Content) != 2 || last.Content[0].Type != "text" ||
		last.Content[1].Type != "tool_reference" || last.Content[1].ToolName != "orders_lookup" {
		t.Fatalf("tool result = %+v", last)
	}
}

func TestResponsesNativeFormUsesClientToolSearch(t *testing.T) {
	_, second := loadingTurns()
	client := newDeferredClient(t, APIResponses, "")
	body, err := encodersByAPI()[APIResponses](client, second)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Tools []map[string]any `json:"tools"`
		Input []map[string]any `json:"input"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Tools) != 3 || payload.Tools[0]["type"] != "tool_search" || payload.Tools[0]["execution"] != "client" ||
		payload.Tools[1]["name"] != "orders_lookup" || payload.Tools[1]["defer_loading"] != true ||
		payload.Tools[2]["name"] != "orders_refund" || payload.Tools[2]["defer_loading"] != true {
		t.Fatalf("tools = %v", payload.Tools)
	}
	if len(payload.Input) != 3 {
		t.Fatalf("input = %v", payload.Input)
	}
	call, output := payload.Input[1], payload.Input[2]
	if call["type"] != "tool_search_call" || call["call_id"] != "call_1" || call["execution"] != "client" {
		t.Fatalf("call = %v", call)
	}
	if args, ok := call["arguments"].(map[string]any); !ok || args["names"] == nil {
		t.Fatalf("a tool_search_call carries its arguments as an object: %v", call["arguments"])
	}
	loaded, _ := output["tools"].([]any)
	if output["type"] != "tool_search_output" || output["call_id"] != "call_1" || len(loaded) != 1 ||
		loaded[0].(map[string]any)["name"] != "orders_lookup" {
		t.Fatalf("output = %v", output)
	}
}

// The Model's tool_search_call comes back as a call to the search tool, with
// arguments given as an object.
func TestResponsesStreamReadsAToolSearchCall(t *testing.T) {
	var item responsesOutputItem
	if err := json.Unmarshal([]byte(`{"type":"tool_search_call","execution":"client","call_id":"c1","status":"completed","arguments":{"names":["orders.lookup"]}}`), &item); err != nil {
		t.Fatal(err)
	}
	stream := newResponsesDecoder(map[string]string{"search_tools": models.SearchToolName})
	stream.finishResponsesItem(0, item, nil)
	if len(stream.queue) != 1 || stream.queue[0].Kind != models.ModelEventKindToolCall {
		t.Fatalf("queue = %+v", stream.queue)
	}
	call := stream.queue[0].ToolCall
	if call.ToolID != models.SearchToolName || string(call.ID) != "c1" || !json.Valid(call.Arguments) || !strings.Contains(string(call.Arguments), "orders.lookup") {
		t.Fatalf("call = %+v (%s)", call, call.Arguments)
	}
}

// A loaded tool whose reference left the history stays visible, as a plain tool.
func TestAnUnreferencedLoadedToolIsSentPlain(t *testing.T) {
	_, second := loadingTurns()
	second.Messages = second.Messages[:1]
	layout := newDeferredLayout(second, true)
	var labels []string
	for _, tool := range layout.tools {
		label := tool.spec.ID
		if tool.deferred {
			label += "*"
		}
		labels = append(labels, label)
	}
	if got := strings.Join(labels, " "); got != "orders.lookup search_tools orders.refund*" {
		t.Fatalf("layout = %s", got)
	}
}
