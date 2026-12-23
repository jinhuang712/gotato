package workload_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

var errProvider = errors.New("provider unavailable")

// rigFault names what the rig's model and tool do while it is armed.
type rigFault struct {
	// model is "error" (Stream returns an error) or "midstream" (the reply
	// starts, then its stream fails), at the call named by afterTool.
	model     string
	afterTool bool
	// tool is "panic" or "hang".
	tool string
}

// rig is one Runner over a store, with a model and a tool that follow the
// armed fault. A prompt that holds "use-tool" has the model call the tool
// once; every other prompt gets a plain reply.
type rig struct {
	t      *testing.T
	runner *host.Runner
	store  store.Records

	mu       sync.Mutex
	fault    rigFault
	requests []models.ModelRequest
	started  chan struct{}
}

func (r *rig) arm(f rigFault) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fault = f
	r.started = make(chan struct{})
}

func (r *rig) heal() { r.arm(rigFault{}) }

func (r *rig) current() (rigFault, chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.fault, r.started
}

type rigModel struct{ r *rig }

type midstreamError struct{ sent bool }

func (m *midstreamError) Recv(context.Context) (models.ModelEvent, error) {
	if !m.sent {
		m.sent = true
		return models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: "half a rep"}, nil
	}
	return models.ModelEvent{}, errProvider
}

func (*midstreamError) Close() error { return nil }

type scripted struct {
	events []models.ModelEvent
}

func (s *scripted) Recv(context.Context) (models.ModelEvent, error) {
	if len(s.events) == 0 {
		return models.ModelEvent{}, io.EOF
	}
	e := s.events[0]
	s.events = s.events[1:]
	return e, nil
}

func (*scripted) Close() error { return nil }

func (m rigModel) Stream(_ context.Context, request models.ModelRequest) (models.ModelStream, error) {
	f, _ := m.r.current()
	messages := make([]models.Message, len(request.Messages))
	for i, msg := range request.Messages {
		messages[i] = msg.Clone()
	}
	request.Messages = messages
	last := messages[len(messages)-1]
	afterTool := last.Role == models.RoleToolResult
	m.r.mu.Lock()
	m.r.requests = append(m.r.requests, request)
	m.r.mu.Unlock()
	if f.model != "" && f.afterTool == afterTool {
		if f.model == "error" {
			return nil, errProvider
		}
		return &midstreamError{}, nil
	}
	switch {
	case afterTool:
		return &scripted{[]models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Text: "done"}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}, nil
	case strings.Contains(models.TextOf(last), "use-tool"):
		call := models.ToolCall{ID: "call-" + models.ToolCallID(models.TextOf(last)[len("use-tool "):]), ToolID: "probe", Arguments: []byte(`{}`)}
		return &scripted{[]models.ModelEvent{{Kind: models.ModelEventKindToolCall, ToolCall: &call}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls}}}, nil
	default:
		return &scripted{[]models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Text: "ok"}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}, nil
	}
}

// Config states nothing: no window, no retention, no sampling.
func (m rigModel) Config() models.ModelConfig { return models.ModelConfig{} }

type rigTool struct{ r *rig }

func (rigTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: "probe", Name: "probe", Description: "a probe", InputSchema: []byte(`{"type":"object"}`)}
}

func (t rigTool) Execute(ctx context.Context, _ models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	f, started := t.r.current()
	switch f.tool {
	case "panic":
		panic("the probe broke")
	case "hang":
		close(started)
		<-ctx.Done()
		return models.ToolResult{}, ctx.Err()
	}
	return models.ToolResult{Status: models.ToolResultStatusOK, Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "probed"}}}, nil
}

// flakyStore counts the writes made through it since its last reset, keeps
// the Messages the store held after each, and fails the write numbered
// failAt (from 1) once.
type flakyStore struct {
	store.Records
	store.Liveness

	mu     sync.Mutex
	writes int
	failAt int
	states [][]models.Message
}

func (s *flakyStore) store() store.Store { return store.Store{Records: s, Liveness: s} }

func (s *flakyStore) reset(failAt int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writes, s.failAt, s.states = 0, failAt, nil
}

func (s *flakyStore) write(ctx context.Context, id string, do func() error) error {
	s.mu.Lock()
	s.writes++
	if s.writes == s.failAt {
		s.mu.Unlock()
		return errors.New("the disk is full")
	}
	s.mu.Unlock()
	if err := do(); err != nil {
		return err
	}
	stored, err := store.Open(ctx, s.Records, id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.states = append(s.states, stored.Messages())
	s.mu.Unlock()
	return nil
}

func (s *flakyStore) Create(ctx context.Context, id string, entries []record.Entry, h record.Header) error {
	return s.write(ctx, id, func() error { return s.Records.Create(ctx, id, entries, h) })
}

func (s *flakyStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, h record.Header) error {
	return s.write(ctx, id, func() error { return s.Records.Append(ctx, id, after, entries, h) })
}

func newRig(t *testing.T) (*rig, *flakyStore) {
	t.Helper()
	mem := store.NewMemoryStore()
	st := &flakyStore{Records: mem, Liveness: mem}
	r := &rig{t: t, store: st}
	runner, err := host.New(workload.WithAgents(host.Config{Store: st.store()}, []profile.AgentProfile{{
		Name: "probe", Model: rigModel{r}, Tools: []models.Tool{rigTool{r}},
	}}...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close(context.Background()) })
	r.runner = runner
	r.heal()
	return r, st
}

// seed creates a Session and plays one finished Run on it, so the fault
// strikes a Session with history.
func (r *rig) seed() (string, []models.Message) {
	r.t.Helper()
	ctx := context.Background()
	s, err := r.runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "probe"})
	if err != nil {
		r.t.Fatal(err)
	}
	if res, err := r.runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "use-tool one"}); err != nil || res.Result.Status != core.RunStatusCompleted {
		r.t.Fatalf("the first Run = %+v, %v", res.Result, err)
	}
	return s.ID, r.load(s.ID)
}

func (r *rig) load(id string) []models.Message {
	r.t.Helper()
	loaded, err := store.Open(context.Background(), r.store, id)
	if err != nil {
		r.t.Fatalf("the Session did not load: %v", err)
	}
	return loaded.Messages()
}

type outcome struct {
	res host.RunResponse
	err error
}

// settled runs a request and fails the test if the Run does not return.
func (r *rig) settled(request host.RunRequest) (host.RunResponse, error) {
	r.t.Helper()
	done := make(chan outcome, 1)
	go func() {
		res, err := r.runner.Run(context.Background(), request)
		done <- outcome{res, err}
	}()
	select {
	case o := <-done:
		return o.res, o.err
	case <-time.After(10 * time.Second):
		r.t.Fatal("the Run did not settle")
		return host.RunResponse{}, nil
	}
}

// wantSettled checks that a Run that met a fault ended with a status that is
// not "running", and with a cause unless it completed.
func wantSettled(t *testing.T, res host.RunResponse, want core.RunStatus) {
	t.Helper()
	got := res.Result.Status
	if got == "" || got == core.RunStatusRunning {
		t.Fatalf("the Run did not settle: %+v", res.Result)
	}
	if want != "" && got != want {
		t.Fatalf("the Run settled as %s, want %s (%+v)", got, want, res.Result.Error)
	}
	if got != core.RunStatusCompleted && (res.Result.Error == nil || res.Result.Error.Code == "") {
		t.Fatalf("the Run settled as %s with no cause", got)
	}
	if got == core.RunStatusCompleted && res.Result.Error != nil {
		t.Fatalf("the Run completed and carries an error: %v", res.Result.Error)
	}
}

// wantUsable checks that a Session stays usable after a fault: the Record holds
// the steps committed before it, and the next Run on a healthy Session succeeds
// with a first request that holds what the store holds.
func (r *rig) wantUsable(id string, before []models.Message) {
	r.t.Helper()
	r.heal()
	after := r.load(id)
	if len(after) < len(before) || reftasks.Shape(after[:len(before)]) != reftasks.Shape(before) {
		r.t.Fatalf("the Record lost or changed a committed step:\n%s\nwas\n%s", reftasks.Shape(after), reftasks.Shape(before))
	}
	res, err := r.settled(host.RunRequest{SessionID: id, Prompt: "use-tool next"})
	if err != nil || res.Result.Status != core.RunStatusCompleted {
		r.t.Fatalf("the next Run = %+v, %v", res.Result, err)
	}
	r.mu.Lock()
	var first models.ModelRequest
	for _, request := range r.requests {
		// The next Run's first request is the first one that holds its prompt.
		if strings.Contains(models.TextOf(request.Messages[len(request.Messages)-1]), "use-tool next") {
			first = request
			break
		}
	}
	r.mu.Unlock()
	// The model sees the stored history as ForModel reduces it, then the
	// new prompt.
	seen := core.ForModel(after)
	if len(first.Messages) != len(seen)+1 || reftasks.Shape(first.Messages[:len(seen)]) != reftasks.Shape(seen) {
		r.t.Fatalf("the next Run's first request does not hold the stored history:\n%s\nstored\n%s", reftasks.Shape(first.Messages), reftasks.Shape(seen))
	}
	final := r.load(id)
	if len(final) <= len(after) || reftasks.Shape(final[:len(after)]) != reftasks.Shape(after) {
		r.t.Fatalf("the next Run did not extend the Record:\n%s\nafter the fault\n%s", reftasks.Shape(final), reftasks.Shape(after))
	}
}

// unrepaired leaves out the answers that opening a Session adds to tool calls
// left open.
func unrepaired(messages []models.Message) []models.Message {
	var out []models.Message
	for _, m := range messages {
		if !strings.HasPrefix(string(m.ID), "repair-") {
			out = append(out, m)
		}
	}
	return out
}
