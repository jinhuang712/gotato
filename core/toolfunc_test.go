package core

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

type weatherInput struct {
	City  string            `json:"city" description:"City to look up."`
	Unit  string            `json:"unit,omitempty" enum:"celsius,fahrenheit"`
	Days  int               `json:"days,omitempty"`
	Exact *bool             `json:"exact,omitempty"`
	Score float64           `json:"score,omitempty"`
	Tags  []string          `json:"tags,omitempty"`
	Notes map[string]string `json:"notes,omitempty"`
	Extra struct {
		Nested string `json:"nested"`
	} `json:"extra,omitzero"`
	Skipped string `json:"-"`
	private string //nolint:unused // fixture: the derived schema must skip unexported fields
}

type weatherOutput struct {
	Summary string `json:"summary"`
}

func TestFuncToolDerivesInputSchema(t *testing.T) {
	t.Parallel()
	tool, err := models.NewFuncTool("get_weather", "Return the weather.", func(_ context.Context, in weatherInput) (weatherOutput, error) {
		return weatherOutput{Summary: in.City}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	spec := tool.Spec()
	if spec.ID != "get_weather" || spec.Name != "get_weather" || spec.Description != "Return the weather." {
		t.Fatalf("spec = %+v", spec)
	}
	var schema map[string]any
	if err := json.Unmarshal(spec.InputSchema, &schema); err != nil {
		t.Fatal(err)
	}
	if additional, ok := schema["additionalProperties"].(bool); schema["type"] != "object" || !ok || additional {
		t.Fatalf("schema root = %#v", schema)
	}
	required, _ := schema["required"].([]any)
	if len(required) != 1 || required[0] != "city" {
		t.Fatalf("required = %#v", schema["required"])
	}
	properties, _ := schema["properties"].(map[string]any)
	if len(properties) != 8 {
		t.Fatalf("properties = %#v", properties)
	}
	for name, want := range map[string]string{
		"city":  "string",
		"unit":  "string",
		"days":  "integer",
		"exact": "boolean",
		"score": "number",
		"tags":  "array",
		"notes": "object",
		"extra": "object",
	} {
		property, _ := properties[name].(map[string]any)
		if property["type"] != want {
			t.Fatalf("property %s = %#v", name, properties[name])
		}
	}
	if _, declared := properties["Skipped"]; declared {
		t.Fatal("json:\"-\" field reached the Schema")
	}
	if _, declared := properties["private"]; declared {
		t.Fatal("unexported field reached the Schema")
	}
	city, _ := properties["city"].(map[string]any)
	if city["description"] != "City to look up." {
		t.Fatalf("city description = %#v", city)
	}
	unit, _ := properties["unit"].(map[string]any)
	enum, _ := unit["enum"].([]any)
	if len(enum) != 2 || enum[0] != "celsius" || enum[1] != "fahrenheit" {
		t.Fatalf("unit enum = %#v", unit["enum"])
	}
	tags, _ := properties["tags"].(map[string]any)
	items, _ := tags["items"].(map[string]any)
	if items["type"] != "string" {
		t.Fatalf("tags items = %#v", tags["items"])
	}
}

func TestFuncToolRejectsUnsupportedInput(t *testing.T) {
	t.Parallel()
	if _, err := models.NewFuncTool("bad", "", func(_ context.Context, in string) (string, error) { return in, nil }); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("expected invalid argument for non-struct input, got %v", err)
	}
	type cyclic struct {
		Next *cyclic `json:"next,omitempty"`
	}
	if _, err := models.NewFuncTool("cycle", "", func(_ context.Context, _ cyclic) (string, error) { return "", nil }); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("expected invalid argument for recursive input, got %v", err)
	}
	type EmbeddedCycle struct {
		*EmbeddedCycle
	}
	if _, err := models.NewFuncTool("embedded-cycle", "", func(_ context.Context, _ EmbeddedCycle) (string, error) { return "", nil }); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("expected invalid argument for embedded recursive input, got %v", err)
	}
	type channels struct {
		Ch chan int `json:"ch"`
	}
	if _, err := models.NewFuncTool("chan", "", func(_ context.Context, _ channels) (string, error) { return "", nil }); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("expected invalid argument for channel field, got %v", err)
	}
	if _, err := models.NewFuncTool[weatherInput, string]("nil", "", nil); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("expected invalid argument for nil function, got %v", err)
	}
	if _, err := models.NewFuncTool(" ", "", func(_ context.Context, _ weatherInput) (string, error) { return "", nil }); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("expected invalid argument for empty name, got %v", err)
	}
}

type funcToolModel struct {
	arguments string
	calls     int
}

func (m *funcToolModel) Stream(_ context.Context, _ models.ModelRequest) (models.ModelStream, error) {
	call := m.calls
	m.calls++
	if call == 0 {
		return &testStream{events: []models.ModelEvent{
			{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: "call-1", ToolID: "get_weather", Arguments: []byte(m.arguments)}},
			{Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls},
		}}, nil
	}
	return &testStream{events: []models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Text: "done"}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}, nil
}

// Config states nothing: no window, no retention, no sampling.
func (m *funcToolModel) Config() models.ModelConfig { return models.ModelConfig{} }

func TestFuncToolRunsThroughTheLoop(t *testing.T) {
	t.Parallel()
	var seen weatherInput
	agent, err := NewSession(
		context.Background(),
		WithModel(&funcToolModel{arguments: `{"city":"Shenzhen","unit":"celsius"}`}),
		WithTools(weatherTool(t, func(_ context.Context, in weatherInput) (weatherOutput, error) {
			seen = in
			return weatherOutput{Summary: "sunny in " + in.City}, nil
		})),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	result, err := agent.Prompt(context.Background(), models.UserMessage("weather"))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != RunStatusCompleted {
		t.Fatalf("result = %+v", result)
	}
	if seen.City != "Shenzhen" || seen.Unit != "celsius" {
		t.Fatalf("decoded arguments = %+v", seen)
	}
}

func TestFuncToolMalformedArgumentsNeverExecute(t *testing.T) {
	t.Parallel()
	executed := false
	agent, err := NewSession(
		context.Background(),
		WithModel(&funcToolModel{arguments: `{"unit":"celsius"}`}),
		WithTools(weatherTool(t, func(_ context.Context, _ weatherInput) (weatherOutput, error) {
			executed = true
			return weatherOutput{}, nil
		})),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	// Invalid arguments settle as a failed Tool Result the Model can correct;
	// the Run continues (GOALS.md O8).
	result, err := agent.Prompt(context.Background(), models.UserMessage("weather"))
	if err != nil || result.Status != RunStatusCompleted {
		t.Fatalf("run = %+v, %v; invalid arguments must not end the Run", result, err)
	}
	if executed {
		t.Fatal("executor ran with missing required field")
	}
	var failed *models.ToolResult
	for _, m := range agent.Transcript().Messages() {
		if m.ToolResult != nil {
			failed = m.ToolResult
		}
	}
	if failed == nil || failed.Status != models.ToolResultStatusFailed || failed.Executed ||
		!strings.Contains(failed.SafeError, "city is required") ||
		!strings.Contains(failed.SafeError, string(models.CodeToolArgumentFailure)) {
		t.Fatalf("tool result = %+v", failed)
	}
}

func TestUnknownToolBecomesFailedToolResult(t *testing.T) {
	t.Parallel()
	model := &namedToolModel{tool: "get_wether"}
	agent, err := NewSession(
		context.Background(),
		WithModel(model),
		WithTools(weatherTool(t, func(_ context.Context, _ weatherInput) (weatherOutput, error) {
			return weatherOutput{}, nil
		})),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	result, err := agent.Prompt(context.Background(), models.UserMessage("weather"))
	if err != nil || result.Status != RunStatusCompleted {
		t.Fatalf("run = %+v, %v; an unknown tool must not end the Run", result, err)
	}
	var failed *models.ToolResult
	for _, m := range agent.Transcript().Messages() {
		if m.ToolResult != nil {
			failed = m.ToolResult
		}
	}
	if failed == nil || failed.Status != models.ToolResultStatusFailed || failed.Executed ||
		!strings.Contains(failed.SafeError, `unknown tool "get_wether"`) || !strings.Contains(failed.SafeError, "get_weather") {
		t.Fatalf("tool result = %+v", failed)
	}
	if model.calls != 2 {
		t.Fatalf("the Model should get a second turn to recover, calls = %d", model.calls)
	}
}

type namedToolModel struct {
	tool  string
	calls int
}

func (m *namedToolModel) Stream(_ context.Context, _ models.ModelRequest) (models.ModelStream, error) {
	m.calls++
	if m.calls == 1 {
		return &testStream{events: []models.ModelEvent{
			{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: "call-1", ToolID: m.tool, Arguments: []byte(`{}`)}},
			{Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls},
		}}, nil
	}
	return &testStream{events: []models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Text: "recovered"}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}, nil
}

// Config states nothing: no window, no retention, no sampling.
func (m *namedToolModel) Config() models.ModelConfig { return models.ModelConfig{} }

func TestFuncToolErrorBecomesFailedToolResult(t *testing.T) {
	t.Parallel()
	agent, err := NewSession(
		context.Background(),
		WithModel(&funcToolModel{arguments: `{"city":"Shenzhen"}`}),
		WithTools(weatherTool(t, func(_ context.Context, _ weatherInput) (weatherOutput, error) {
			return weatherOutput{}, errors.New("upstream is down")
		})),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	events, err := agent.Subscribe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = events.Close() }()
	if _, err := agent.Prompt(context.Background(), models.UserMessage("weather")); err != nil {
		t.Fatal(err)
	}
	var status models.ToolResultStatus
	for {
		event, nextErr := events.Next(context.Background())
		if nextErr != nil {
			t.Fatalf("event stream ended before run_ended: %v", nextErr)
		}
		if ended, ok := event.(ToolEnded); ok {
			status = ended.Status
		}
		if event.Kind() == EventKindRunEnded {
			break
		}
	}
	if status != models.ToolResultStatusFailed {
		t.Fatalf("tool result status = %v, want %q", status, models.ToolResultStatusFailed)
	}
}

func weatherTool(t *testing.T, fn func(context.Context, weatherInput) (weatherOutput, error)) models.Tool {
	t.Helper()
	tool, err := models.NewFuncTool("get_weather", "Return the weather.", fn)
	if err != nil {
		t.Fatal(err)
	}
	return tool
}
