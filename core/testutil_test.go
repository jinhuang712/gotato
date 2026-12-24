package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

func echoToolModel(calls ...string) *testModel {
	var first []models.ModelEvent
	for _, id := range calls {
		first = append(first, models.ModelEvent{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: models.ToolCallID(id), ToolID: "demo.echo", Arguments: []byte(`{"value":"x"}`)}})
	}
	first = append(first, models.ModelEvent{Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls})
	return &testModel{scripts: [][]models.ModelEvent{first, finalScript("done")}}
}

// recordingModel records the transcript it received on every call so a test can
// prove exactly which Turn a control Message reached the Model.
type recordingModel struct {
	mu       sync.Mutex
	requests [][]models.Message
	offered  [][]models.ToolSpec
	scripts  [][]models.ModelEvent
	started  chan int
	gate     chan struct{}
}

// heldModel plays one script per call, and holds each call until the test
// sends to its gate.
func heldModel(scripts ...[]models.ModelEvent) *recordingModel {
	const calls = 8
	return &recordingModel{scripts: scripts, started: make(chan int, calls), gate: make(chan struct{}, calls)}
}

func (m *recordingModel) Stream(_ context.Context, request models.ModelRequest) (models.ModelStream, error) {
	m.mu.Lock()
	index := len(m.requests)
	m.requests = append(m.requests, cloneMessages(request.Messages))
	m.offered = append(m.offered, cloneToolSpecs(request.Tools))
	if index >= len(m.scripts) {
		scripted := len(m.scripts)
		m.mu.Unlock()
		return nil, fmt.Errorf("recordingModel: unexpected Model call %d with only %d scripted response(s)", index, scripted)
	}
	events := m.scripts[index]
	m.mu.Unlock()
	if m.started != nil {
		m.started <- index
	}
	if m.gate != nil {
		<-m.gate
	}
	return &testStream{events: events}, nil
}

// Config states nothing: no window, no retention, no sampling.
func (m *recordingModel) Config() models.ModelConfig { return models.ModelConfig{} }

func (m *recordingModel) transcript(call int) []models.Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	if call >= len(m.requests) {
		return nil
	}
	return m.requests[call]
}

func (m *recordingModel) toolIDs(call int) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if call >= len(m.offered) {
		return nil
	}
	ids := make([]string, 0, len(m.offered[call]))
	for _, spec := range m.offered[call] {
		ids = append(ids, spec.ID)
	}
	return ids
}

func (m *recordingModel) calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.requests)
}

func containsUserText(messages []models.Message, text string) bool {
	for _, message := range messages {
		if message.Role == models.RoleUser && strings.Contains(models.TextOf(message), text) {
			return true
		}
	}
	return false
}

func toolCallScript() []models.ModelEvent {
	return []models.ModelEvent{
		{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: "call-1", ToolID: "demo.echo", Arguments: []byte(`{"value":"x"}`)}},
		{Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls},
	}
}

func finalScript(text string) []models.ModelEvent {
	return []models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Text: text}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}
}

// hangLimit is testkit.HangLimit for the tests inside this package, which
// testkit imports.
const hangLimit = 30 * time.Second

// eventually waits until ok holds, and fails the test when it does not. It is
// testkit.Eventually for the tests inside this package.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(hangLimit); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited %s in vain for %s", hangLimit, what)
		}
	}
}

// awaitValue waits for a value of from, or for its end. It is testkit.Receive for
// the tests inside this package.
func awaitValue[T any](t *testing.T, what string, from <-chan T) (value T) {
	t.Helper()
	select {
	case value = <-from:
	case <-time.After(hangLimit):
		t.Fatalf("waited %s in vain for %s", hangLimit, what)
	}
	return value
}

func waitForCall(t *testing.T, started chan int, want int) {
	t.Helper()
	got := awaitValue(t, fmt.Sprintf("Model call %d to start", want), started)
	if got != want {
		t.Fatalf("Model call index = %d, want %d", got, want)
	}
}

type overflowError struct{ overflow bool }

func (e overflowError) Error() string         { return "refused: too long" }
func (e overflowError) ContextOverflow() bool { return e.overflow }

func searchCall(id string, arguments map[string]any) []models.ModelEvent {
	encoded, _ := json.Marshal(arguments)
	return []models.ModelEvent{
		{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: models.ToolCallID(id), ToolID: models.PickToolName, Arguments: encoded}},
		{Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls},
	}
}

func callTool(id, toolID string) []models.ModelEvent {
	return []models.ModelEvent{
		{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: models.ToolCallID(id), ToolID: toolID, Arguments: []byte(`{}`)}},
		{Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls},
	}
}

func resultOf(t *testing.T, model *recordingModel, request int, callID string) models.ToolResult {
	t.Helper()
	model.mu.Lock()
	defer model.mu.Unlock()
	for _, message := range model.requests[request] {
		if message.ToolResult != nil && string(message.ToolResult.CallID) == callID {
			result := message.ToolResult.Clone()
			result.Content = cloneParts(message.Parts)
			return result
		}
	}
	t.Fatalf("request %d holds no result for %s", request, callID)
	return models.ToolResult{}
}

func textOfResult(result models.ToolResult) string {
	return models.TextOf(models.Message{Parts: result.Content})
}

// catalogOf is the description pick was offered with in a request: the catalog
// of the ToolSets.
func catalogOf(model *recordingModel, request int) string {
	model.mu.Lock()
	defer model.mu.Unlock()
	for _, spec := range model.offered[request] {
		if spec.ID == models.PickToolName {
			return spec.Description
		}
	}
	return ""
}

func newSearchSession(t *testing.T, model models.Model, options ...SessionOption) *Session {
	t.Helper()
	agent, err := NewSession(context.Background(), append([]SessionOption{WithModel(model)}, options...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.Close(context.Background()) })
	return agent
}

type testStream struct {
	mu     sync.Mutex
	events []models.ModelEvent
	index  int
	block  <-chan struct{}
}

func (s *testStream) Recv(ctx context.Context) (models.ModelEvent, error) {
	s.mu.Lock()
	block := s.block
	s.mu.Unlock()
	if block != nil {
		select {
		case <-block:
			s.mu.Lock()
			s.block = nil
			s.mu.Unlock()
		case <-ctx.Done():
			return models.ModelEvent{}, ctx.Err()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.index >= len(s.events) {
		return models.ModelEvent{}, io.EOF
	}
	event := s.events[s.index]
	s.index++
	return event, nil
}
func (s *testStream) Close() error { return nil }

type testModel struct {
	mu      sync.Mutex
	calls   int
	scripts [][]models.ModelEvent
	started chan struct{}
	block   <-chan struct{}
	last    models.ModelRequest
}

func (m *testModel) Stream(_ context.Context, request models.ModelRequest) (models.ModelStream, error) {
	m.mu.Lock()
	index := m.calls
	m.calls++
	m.last = request
	if m.started != nil {
		select {
		case m.started <- struct{}{}:
		default:
		}
	}
	var events []models.ModelEvent
	if len(m.scripts) > 0 {
		events = m.scripts[min(index, len(m.scripts)-1)]
	}
	block := m.block
	m.mu.Unlock()
	return &testStream{events: events, block: block}, nil
}

// Config states nothing: no window, no retention, no sampling.
func (m *testModel) Config() models.ModelConfig { return models.ModelConfig{} }

type toolModel struct {
	calls int
	mu    sync.Mutex
}

func (m *toolModel) Stream(_ context.Context, _ models.ModelRequest) (models.ModelStream, error) {
	m.mu.Lock()
	call := m.calls
	m.calls++
	m.mu.Unlock()
	if call == 0 {
		return &testStream{events: toolCallScript()}, nil
	}
	return &testStream{events: finalScript("final")}, nil
}

// Config states nothing: no window, no retention, no sampling.
func (m *toolModel) Config() models.ModelConfig { return models.ModelConfig{} }

func (m *testModel) lastRequest() models.ModelRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.last
}

// hookPreparer is a TurnPreparer that calls onPrepare, which says whether it
// changed the Transcript.
type hookPreparer struct{ onPrepare func(PendingTurn) bool }

func (p *hookPreparer) PrepareTurn(_ context.Context, pending PendingTurn) (TurnPrepared, error) {
	return TurnPrepared{Changed: p.onPrepare(pending)}, nil
}

// goPrompt runs a Prompt on a goroutine of its own.
func goPrompt(ctx context.Context, s *Session, text string) <-chan promptResponse {
	done := make(chan promptResponse, 1)
	go func() {
		result, err := s.Prompt(ctx, models.UserMessage(text))
		done <- promptResponse{result: result, err: err}
	}()
	return done
}
