package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

func storedEvent(number uint64) Event {
	return TurnStarted{Time: time.Now(), SessionID: "s", Number: number}
}

// next reads one Event, failing the test when none comes.
func next(t *testing.T, sub Subscription) Event {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	event, err := sub.Next(ctx)
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	return event
}

// journalTranscript is a Transcript that is a Journal: it numbers the Events
// it is given, keeps each write, and records the number of Messages committed
// before it. It fails a write that holds an Event of kind failAt with failErr.
// If hold is not nil, a write that holds a kind in holdKinds waits on it.
type journalTranscript struct {
	recordingTranscript

	mu        sync.Mutex
	writes    [][]Event
	before    []int
	last      uint64
	failAt    EventKind
	failErr   error
	hold      chan struct{}
	holdKinds map[EventKind]bool
	writing   chan struct{}
	// durable makes the Transcript declare a durable Journal, with the Events a
	// store has (empty here).
	durable bool
}

// EventsAfter has nothing to read again: no test subscriber falls behind.
func (j *journalTranscript) EventsAfter(context.Context, uint64, int) ([]Event, error) {
	return nil, nil
}

// Capabilities declares the Journal: the one that writes, not the embedded one.
func (j *journalTranscript) Capabilities() Capabilities {
	if j.durable {
		return Capabilities{Journal: j, Durable: true, Events: j}
	}
	return Capabilities{Journal: j}
}

func (j *journalTranscript) Write(_ context.Context, events []Event) ([]Event, error) {
	committed := j.Len()
	for _, event := range events {
		if j.hold != nil && j.holdKinds[event.Kind()] {
			if j.writing != nil {
				j.writing <- struct{}{}
			}
			<-j.hold
		}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, event := range events {
		if j.failAt != "" && event.Kind() == j.failAt {
			return nil, j.failErr
		}
	}
	out := make([]Event, len(events))
	for i, event := range events {
		j.last++
		out[i] = withNumber(event, j.last)
	}
	j.writes = append(j.writes, out)
	j.before = append(j.before, committed)
	return out, nil
}

func (j *journalTranscript) kinds() []EventKind {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []EventKind
	for _, write := range j.writes {
		for _, event := range write {
			out = append(out, event.Kind())
		}
	}
	return out
}

// shape names each write by the kinds it holds, joined by "+".
func (j *journalTranscript) shape() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []string
	for _, write := range j.writes {
		names := make([]string, len(write))
		for i, event := range write {
			names[i] = string(event.Kind())
		}
		out = append(out, strings.Join(names, "+"))
	}
	return out
}

func echoToolModel(calls ...string) *testModel {
	var first []models.ModelEvent
	for _, id := range calls {
		first = append(first, models.ModelEvent{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: models.ToolCallID(id), ToolID: "demo.echo", Arguments: []byte(`{"value":"x"}`)}})
	}
	first = append(first, models.ModelEvent{Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls})
	return &testModel{scripts: [][]models.ModelEvent{first, {{Kind: models.ModelEventKindTextDelta, Text: "done"}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}}
}

// recorder reads a Session's stream on its own goroutine.
type recorder struct {
	t   *testing.T
	s   *Session
	sub Subscription
	mu  sync.Mutex
	got []Event
}

func recordAll(t *testing.T, s *Session) *recorder {
	t.Helper()
	sub, err := s.Subscribe(context.Background(), SubscribeBuffer(1<<14))
	if err != nil {
		t.Fatal(err)
	}
	r := &recorder{t: t, s: s, sub: sub}
	go func() {
		for {
			event, err := sub.Next(context.Background())
			if err != nil {
				return
			}
			r.mu.Lock()
			r.got = append(r.got, event)
			r.mu.Unlock()
		}
	}()
	t.Cleanup(func() { _ = sub.Close() })
	return r
}

// events returns the Events once the recorder has read all that the Session
// published.
func (r *recorder) events() []Event {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		count := uint64(len(r.got))
		r.mu.Unlock()
		if count >= r.s.published() {
			break
		}
		time.Sleep(time.Millisecond)
	}
	r.mu.Lock()
	got := append([]Event(nil), r.got...)
	r.mu.Unlock()
	requireRunSpans(r.t, got)
	return got
}

// requireRunSpans fails the test when an Event that carries a RunID lies
// outside the span of that Run, between its run_started and its run_ended.
func requireRunSpans(t *testing.T, events []Event) {
	t.Helper()
	open := map[models.RunID]bool{}
	ended := map[models.RunID]bool{}
	for index, event := range events {
		run := event.Head().RunID
		switch {
		case run == "":
		case event.Kind() == EventKindRunStarted:
			open[run] = true
		case event.Kind() == EventKindRunEnded:
			if !open[run] {
				t.Errorf("event %d: run_ended of %s outside its span", index, run)
			}
			open[run], ended[run] = false, true
		case !open[run]:
			t.Errorf("event %d: %s of %s outside its run_started and run_ended", index, event.Kind(), run)
		}
	}
}

func (r *recorder) kinds() []EventKind {
	var out []EventKind
	for _, event := range r.events() {
		out = append(out, event.Kind())
	}
	return out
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

func waitForCall(t *testing.T, started chan int, want int) {
	t.Helper()
	select {
	case got := <-started:
		if got != want {
			t.Fatalf("Model call index = %d, want %d", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("Model call %d never started", want)
	}
}

type overflowError struct{ overflow bool }

func (e overflowError) Error() string         { return "refused: too long" }
func (e overflowError) ContextOverflow() bool { return e.overflow }

type countingTool struct {
	mu    sync.Mutex
	calls int
}

func (t *countingTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: "demo.echo", InputSchema: []byte(`{"type":"object","required":["value"],"properties":{"value":{"type":"string"}},"additionalProperties":false}`)}
}

func (t *countingTool) Execute(_ context.Context, _ models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	t.mu.Lock()
	t.calls++
	t.mu.Unlock()
	return models.ToolResult{Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "tool-ok"}}}, nil
}

func (t *countingTool) count() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.calls
}

type namedTool struct {
	id      string
	hold    chan struct{}
	arrive  chan string
	tracker *concurrencyTracker
	seq     bool
}

func (t *namedTool) Spec() models.ToolSpec {
	return models.ToolSpec{
		ID:          t.id,
		Sequential:  t.seq,
		InputSchema: []byte(`{"type":"object","properties":{},"additionalProperties":false}`),
	}
}

func (t *namedTool) Execute(ctx context.Context, _ models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	if t.tracker != nil {
		t.tracker.enter()
		defer t.tracker.leave()
	}
	if t.arrive != nil {
		t.arrive <- t.id
	}
	if t.hold != nil {
		select {
		case <-t.hold:
		case <-ctx.Done():
			return models.ToolResult{}, ctx.Err()
		}
	}
	return models.ToolResult{Content: []models.ContentPart{{Kind: models.ContentKindText, Text: t.id}}}, nil
}

type concurrencyTracker struct {
	mu     sync.Mutex
	active int
	peak   int
}

func (c *concurrencyTracker) enter() {
	c.mu.Lock()
	c.active++
	if c.active > c.peak {
		c.peak = c.active
	}
	c.mu.Unlock()
}

func (c *concurrencyTracker) leave() {
	c.mu.Lock()
	c.active--
	c.mu.Unlock()
}

func (c *concurrencyTracker) activeValue() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.active
}

func (c *concurrencyTracker) peakValue() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.peak
}

type stubToolSet struct {
	name  string
	tools []models.Tool
	err   error
	calls int
}

func (s *stubToolSet) Spec() models.ToolSetSpec { return models.ToolSetSpec{Name: s.name} }

func (s *stubToolSet) Tools(_ context.Context) ([]models.Tool, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	return s.tools, nil
}

// docTool is a Tool with a description that counts its runs.
type docTool struct {
	id, description string
	effect          models.ToolEffect
	runs            atomic.Int32
}

func (t *docTool) Spec() models.ToolSpec {
	return models.ToolSpec{
		ID: t.id, Description: t.description, Effect: t.effect,
		InputSchema: []byte(`{"type":"object","properties":{},"additionalProperties":false}`),
	}
}

func (t *docTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	t.runs.Add(1)
	return models.ToolResult{Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "ran " + t.id}}}, nil
}

type describedSet struct {
	name, description string
	tools             []models.Tool
}

func (s *describedSet) Spec() models.ToolSetSpec {
	return models.ToolSetSpec{Name: s.name, Description: s.description}
}
func (s *describedSet) Tools(context.Context) ([]models.Tool, error) { return s.tools, nil }

func ordersSet() (*describedSet, map[string]*docTool) {
	tools := map[string]*docTool{
		"lookup": {id: "lookup", description: "Look up one order by its number", effect: models.ToolEffectRead},
		"list":   {id: "list_open", description: "List the open orders of a customer", effect: models.ToolEffectRead},
		"refund": {id: "refund", description: "Refund a payment for an order", effect: models.ToolEffectWriteExternal},
	}
	return &describedSet{name: "orders", description: "Order lookup and refunds",
		tools: []models.Tool{tools["lookup"], tools["list"], tools["refund"]}}, tools
}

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

func descriptionOf(model *recordingModel, request int, id string) string {
	model.mu.Lock()
	defer model.mu.Unlock()
	for _, spec := range model.offered[request] {
		if spec.ID == id {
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

// recordingTranscript is an external Transcript that records appends.
type recordingTranscript struct {
	mu       sync.Mutex
	messages []models.Message
	appends  int
}

func (t *recordingTranscript) Len() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.messages)
}

func (t *recordingTranscript) Messages() []models.Message {
	t.mu.Lock()
	defer t.mu.Unlock()
	return cloneMessages(t.messages)
}

// Capabilities declares nothing: a recordingTranscript stores no Events.
func (t *recordingTranscript) Capabilities() Capabilities { return Capabilities{} }

func (t *recordingTranscript) Append(message models.Message) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.messages = append(t.messages, message)
	t.appends++
	return nil
}

// bigTool returns a Result of size bytes of text.
type bigTool struct{ size int }

func (t bigTool) Spec() models.ToolSpec { return (&scriptedTool{}).Spec() }
func (t bigTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	return models.ToolResult{Executed: true, Content: []models.ContentPart{{Kind: models.ContentKindText, Text: strings.Repeat("x", t.size)}}}, nil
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

type scriptedTool struct {
	calls int
	mu    sync.Mutex
}

func (t *scriptedTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: "demo.echo", InputSchema: []byte(`{"type":"object","required":["value"],"properties":{"value":{"type":"string"}},"additionalProperties":false}`)}
}
func (t *scriptedTool) Execute(_ context.Context, _ models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	t.mu.Lock()
	t.calls++
	t.mu.Unlock()
	return models.ToolResult{Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "tool-ok"}}}, nil
}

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
		return &testStream{events: []models.ModelEvent{{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: "call-1", ToolID: "demo.echo", Arguments: []byte(`{"value":"x"}`)}}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls}}}, nil
	}
	return &testStream{events: []models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Text: "final"}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}, nil
}

// Config states nothing: no window, no retention, no sampling.
func (m *toolModel) Config() models.ModelConfig { return models.ModelConfig{} }

func (m *testModel) lastRequest() models.ModelRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.last
}

// countingPre is a PreToolUse that allows every call and counts them.
type countingPre struct{ calls atomic.Int32 }

func (p *countingPre) Before(context.Context, models.ToolUse) (PreToolDecision, error) {
	p.calls.Add(1)
	return PreToolDecision{}, nil
}

// hookPreparer is a TurnPreparer that calls onPrepare, which says whether it
// changed the Transcript.
type hookPreparer struct{ onPrepare func(PendingTurn) bool }

func (p *hookPreparer) PrepareTurn(_ context.Context, pending PendingTurn) (TurnPrepared, error) {
	return TurnPrepared{Changed: p.onPrepare(pending)}, nil
}
