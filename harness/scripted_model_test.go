package harness

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// overflowError refuses a request as too long and names no limit.
type overflowError struct{}

func (overflowError) Error() string         { return "HTTP 400: too long" }
func (overflowError) Public() string        { return "HTTP 400: too long" }
func (overflowError) ContextOverflow() bool { return true }

// scriptedModel answers each request with the step of its place: an error, a
// testkit.Script or an interleaved, and past the last with a summary.
type scriptedModel struct {
	mu       sync.Mutex
	steps    []any
	requests []models.ModelRequest
}

func (m *scriptedModel) Config() models.ModelConfig {
	return models.ModelConfig{Facts: models.ModelFacts{Window: models.WindowTokens(12_000)}}
}

func (m *scriptedModel) Stream(ctx context.Context, req models.ModelRequest) (models.ModelStream, error) {
	m.mu.Lock()
	m.requests = append(m.requests, req)
	idx := len(m.requests) - 1
	var step any
	if idx < len(m.steps) {
		step = m.steps[idx]
	}
	m.mu.Unlock()
	if err, ok := step.(error); ok {
		return nil, err
	}
	if step, ok := step.(interleaved); ok {
		step.do()
		return testkit.NewFakeModel(step.script).Stream(ctx, req)
	}
	if script, ok := step.(testkit.Script); ok {
		return testkit.NewFakeModel(script).Stream(ctx, req)
	}
	return testkit.NewFakeModel(testkit.Text("## What happened\n- edited app.py")).Stream(ctx, req)
}

// sent returns the requests the model was sent, in order.
func (m *scriptedModel) sent() []models.ModelRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.requests)
}

// textOf is the text of every Message of a request.
func textOf(request models.ModelRequest) string {
	var body strings.Builder
	for _, message := range request.Messages {
		body.WriteString(models.TextOf(message))
		body.WriteByte('\n')
	}
	return body.String()
}

// stubTool is a tool that answers every call with body, or "ok", and with meta.
type stubTool struct {
	id    string
	body  string
	about string
	meta  map[string]string
}

func (t stubTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: t.id, Description: "stub" + t.about, InputSchema: json.RawMessage(`{"type":"object"}`)}
}

func (t stubTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	body := t.body
	if body == "" {
		body = "ok"
	}
	return models.ToolResult{
		Status:   models.ToolResultStatusOK,
		Content:  []models.ContentPart{{Kind: models.ContentKindText, Text: body}},
		Metadata: t.meta,
	}, nil
}

// interleaved is a step of a scriptedModel that does something while the call
// is under way, and then answers with script.
type interleaved struct {
	do     func()
	script testkit.Script
}

// overflowPastError refuses a request and names the provider's limit in tokens,
// which is then the budget of the Segments.
type overflowPastError int

func (overflowPastError) Error() string         { return "HTTP 400: too long" }
func (overflowPastError) Public() string        { return "HTTP 400: too long" }
func (overflowPastError) ContextOverflow() bool { return true }
func (o overflowPastError) ContextLimit() int   { return int(o) }
