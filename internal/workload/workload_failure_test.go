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

// O5 (GOALS.md): a failure leaves the Session usable. Every test below
// injects one fault into a Run of a Session that already holds a finished
// Run, through a Runner as a service would, and checks three things: the
// Record keeps every step committed before the fault, the failed Run settles
// with a status and a cause, and the next Run on the healthy Session succeeds
// with a first request that holds the history the store holds.
//
// An instance that dies is TestCrashAtEveryWriteRebuildsTheLastStep (O1),
// and a client that disconnects mid-stream is
// TestStreamDisconnectSettlesAndSavesTheRun (O7), over HTTP.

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

// wantUsable checks the other promises of O5 after a fault: the Record
// holds the steps committed before it, and the next Run on a healthy
// Session succeeds with a first request that holds what the store holds.
func (r *rig) wantUsable(id string, before []models.Message) {
	r.t.Helper()
	r.heal()
	after := r.load(id)
	if len(after) < len(before) || shape(after[:len(before)]) != shape(before) {
		r.t.Fatalf("the Record lost or changed a committed step:\n%s\nwas\n%s", shape(after), shape(before))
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
	if len(first.Messages) != len(seen)+1 || shape(first.Messages[:len(seen)]) != shape(seen) {
		r.t.Fatalf("the next Run's first request does not hold the stored history:\n%s\nstored\n%s", shape(first.Messages), shape(seen))
	}
	final := r.load(id)
	if len(final) <= len(after) || shape(final[:len(after)]) != shape(after) {
		r.t.Fatalf("the next Run did not extend the Record:\n%s\nafter the fault\n%s", shape(final), shape(after))
	}
}

// TestFailureLeavesTheSessionUsable checks GOALS.md O5 fault by fault: a
// provider error (before a reply and mid-reply, on the first call and after
// a tool step), a tool that panics, a tool that hangs until the Run's
// deadline or until the Run is canceled, a store write that fails once, a
// subscriber that stops reading and a stream sink that stops reading. After
// each fault the Run settles, with a cause when the fault failed it
// (wantSettled), the Record keeps the steps committed before it, and the
// next Run on the Session succeeds (wantUsable).
func TestFailureLeavesTheSessionUsable(t *testing.T) {
	t.Run("a provider error", testProviderError)
	t.Run("a tool that panics", testToolPanics)
	t.Run("a tool that hangs", testToolHangs)
	t.Run("a store write that fails once", testStoreWriteFailsOnce)
	t.Run("a subscriber that stops reading", testSubscriberStops)
	t.Run("a stream sink that stops reading", testSinkStops)
}

// testProviderError checks a provider error before a reply and mid-reply, on the first call and after a tool step.
func testProviderError(t *testing.T) {
	for _, tc := range []struct {
		name  string
		fault rigFault
	}{
		{"on the first call", rigFault{model: "error"}},
		{"after a tool step", rigFault{model: "error", afterTool: true}},
		{"mid-reply on the first call", rigFault{model: "midstream"}},
		{"mid-reply after a tool step", rigFault{model: "midstream", afterTool: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := newRig(t)
			id, before := r.seed()
			r.arm(tc.fault)
			res, _ := r.settled(host.RunRequest{SessionID: id, Prompt: "use-tool two"})
			wantSettled(t, res, core.RunStatusFailed)
			r.wantUsable(id, before)
		})
	}
}

// testToolPanics checks a tool that panics.
func testToolPanics(t *testing.T) {
	r, _ := newRig(t)
	id, before := r.seed()
	r.arm(rigFault{tool: "panic"})
	res, _ := r.settled(host.RunRequest{SessionID: id, Prompt: "use-tool two"})
	wantSettled(t, res, "")
	// The panic is a failed tool call the model is told about.
	var failed bool
	for _, m := range r.load(id)[len(before):] {
		if m.ToolResult != nil && m.ToolResult.Status != models.ToolResultStatusOK {
			failed = true
		}
	}
	if !failed && res.Result.Status == core.RunStatusCompleted {
		t.Fatal("the panic left no failed tool result in the Record")
	}
	r.wantUsable(id, before)
}

// testToolHangs checks a tool that hangs until the Run's deadline or until the Run is canceled.
func testToolHangs(t *testing.T) {
	t.Run("until the Run's deadline", func(t *testing.T) {
		r, _ := newRig(t)
		id, before := r.seed()
		r.arm(rigFault{tool: "hang"})
		res, _ := r.settled(host.RunRequest{SessionID: id, Prompt: "use-tool two", Timeout: 100 * time.Millisecond})
		wantSettled(t, res, core.RunStatusDeadlineExceeded)
		r.wantUsable(id, before)
	})
	t.Run("until the Run is canceled", func(t *testing.T) {
		r, _ := newRig(t)
		id, before := r.seed()
		r.arm(rigFault{tool: "hang"})
		_, started := r.current()
		done := make(chan outcome, 1)
		go func() {
			res, err := r.runner.Run(context.Background(), host.RunRequest{SessionID: id, Prompt: "use-tool two"})
			done <- outcome{res, err}
		}()
		select {
		case <-started:
		case <-time.After(10 * time.Second):
			t.Fatal("the tool never started")
		}
		if err := r.runner.AbortSession(context.Background(), id); err != nil {
			t.Fatal(err)
		}
		select {
		case o := <-done:
			wantSettled(t, o.res, core.RunStatusCanceled)
		case <-time.After(10 * time.Second):
			t.Fatal("the Run did not settle after it was canceled")
		}
		r.wantUsable(id, before)
	})
}

// testStoreWriteFailsOnce checks a store write that fails once, at each write
// of a Run in turn.
func testStoreWriteFailsOnce(t *testing.T) {
	// A clean play of the faulted Run counts its writes and keeps the
	// Record after each.
	clean, cleanStore := newRig(t)
	cleanID, _ := clean.seed()
	cleanStore.reset(0)
	if res, err := clean.settled(host.RunRequest{SessionID: cleanID, Prompt: "use-tool two"}); err != nil || res.Result.Status != core.RunStatusCompleted {
		t.Fatalf("a clean Run = %+v, %v", res.Result, err)
	}
	writes, states := cleanStore.writes, cleanStore.states
	if writes < 3 {
		t.Fatalf("a Run made %d writes", writes)
	}
	t.Logf("%d writes in a Run, a failure at each", writes)
	for n := 1; n <= writes; n++ {
		r, store := newRig(t)
		id, before := r.seed()
		store.reset(n)
		res, err := r.settled(host.RunRequest{SessionID: id, Prompt: "use-tool two"})
		wantFailedWriteSettled(t, n, writes, res, err)
		r.wantRecordAfterFailedWrite(id, n, before, states)
		r.wantUsable(id, before)
	}
}

// wantFailedWriteSettled checks how a Run settled when write n of writes
// failed.
func wantFailedWriteSettled(t *testing.T, n, writes int, res host.RunResponse, err error) {
	t.Helper()
	// The last write only releases the Session: every fact of the Run is
	// stored, so that Run completes. A failure of any earlier write does not.
	if releaseOnly := n == writes; releaseOnly != (err == nil && res.Result.Status == core.RunStatusCompleted) {
		t.Fatalf("write %d failed: the Run settled as %q with %v", n, res.Result.Status, err)
	}
	// completed never carries an error: a Run whose reply or end was
	// not written settles as failed, and says why.
	if err != nil && res.Result.Status == core.RunStatusCompleted {
		t.Fatalf("write %d failed: the Run says completed and returns %v", n, err)
	}
	if res.Result.Status == core.RunStatusFailed && !errors.Is(err, host.ErrNotPersisted) {
		t.Fatalf("write %d failed: failed with err = %v, want ErrNotPersisted", n, err)
	}
	if res.Result.Status == "" {
		// A Run refused before it started has no result, and says why.
		if err == nil {
			t.Fatalf("write %d failed: the Run returned neither a result nor an error", n)
		}
	} else {
		wantSettled(t, res, "")
	}
}

// wantRecordAfterFailedWrite checks the Record of Session id after write n
// failed: states holds the Messages after each write of the clean Run.
func (r *rig) wantRecordAfterFailedWrite(id string, n int, before []models.Message, states [][]models.Message) {
	t := r.t
	t.Helper()
	// The Record holds what the write before the failed one left,
	// and nothing the clean Run would not have written.
	held := before
	if n > 1 {
		held = states[n-2]
	}
	// Opening a Session answers a tool call left open with a repair
	// Message that is not stored; it is not a step of the Run.
	got, held, final := unrepaired(r.load(id)), unrepaired(held), unrepaired(states[len(states)-1])
	if len(got) < len(held) || shape(got[:len(held)]) != shape(held) {
		t.Fatalf("write %d failed: the Record holds\n%s\nwant it to start with\n%s", n, shape(got), shape(held))
	}
	if len(got) > len(final) || shape(got) != shape(final[:len(got)]) {
		t.Fatalf("write %d failed: the Record holds\n%s\nwhich the clean Run never wrote", n, shape(got))
	}
}

// testSubscriberStops checks a subscriber that stops reading.
func testSubscriberStops(t *testing.T) {
	r, _ := newRig(t)
	ctx := context.Background()
	id, before := r.seed()
	instance, err := r.runner.SubscribeInstance(ctx, core.SubscribeBuffer(1))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = instance.Close() })
	stream, err := r.runner.StreamSession(ctx, id, host.StreamFrom{After: 0})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	res, err := r.settled(host.RunRequest{SessionID: id, Prompt: "use-tool two"})
	if err != nil || res.Result.Status != core.RunStatusCompleted {
		t.Fatalf("a Run with a stalled subscriber = %+v, %v", res.Result, err)
	}
	if got := r.load(id); len(got) != len(before)+4 {
		t.Fatalf("the Run left %d new Messages, want 4:\n%s", len(got)-len(before), shape(got))
	}
	r.wantUsable(id, before)
}

// testSinkStops checks a stream sink that stops reading.
func testSinkStops(t *testing.T) {
	r, _ := newRig(t)
	ctx := context.Background()
	id, before := r.seed()
	release := make(chan struct{})
	got := make(chan struct{})
	var once sync.Once
	finished := make(chan error, 1)
	go func() {
		_, err := r.runner.StreamRun(ctx, host.RunRequest{SessionID: id, Prompt: "use-tool two"}, func(core.Event) error {
			once.Do(func() { close(got) })
			<-release
			return nil
		})
		finished <- err
	}()
	select {
	case <-got:
	case <-time.After(10 * time.Second):
		t.Fatal("the sink got no Event")
	}
	// The sink is stuck; the Run must still settle and be saved.
	deadline := time.Now().Add(10 * time.Second)
	for {
		view, err := r.runner.Record(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if runs := view.Runs; len(runs) == 2 && runs[1].Status == core.RunStatusCompleted {
			break
		}
		if time.Now().After(deadline) {
			close(release)
			t.Fatal("the Run waited for a sink that stopped reading")
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(release)
	if err := <-finished; err != nil {
		t.Fatalf("StreamRun: %v", err)
	}
	r.wantUsable(id, before)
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

// faultStore counts the writes made through it. Once crashAfter writes have
// succeeded, every later write fails, and so does every renewal of the
// instance's Liveness row, as if the instance died there, and the row is
// removed at that moment, as if it had expired, so the next instance takes the
// Sessions over without waiting for a TTL. When record is set, it keeps the
// Transcript the store held after each write.
type faultStore struct {
	store.Records
	store.Liveness

	crashAfter int
	rec        bool

	mu       sync.Mutex
	writes   int
	states   [][]models.Message
	instance string // the ID of the Liveness row the Runner renews
	buried   bool
}

func (s *faultStore) store() store.Store { return store.Store{Records: s, Liveness: s} }

// bury removes the dead instance's row once, as its expiry would.
func (s *faultStore) bury(ctx context.Context) {
	s.mu.Lock()
	row, buried := s.instance, s.buried
	s.buried = true
	s.mu.Unlock()
	if row != "" && !buried {
		_ = s.Liveness.Beat(ctx, store.InstanceRow{ID: row}, 0)
	}
}

func (s *faultStore) write(ctx context.Context, id string, do func() error) error {
	s.mu.Lock()
	if s.crashAfter > 0 && s.writes >= s.crashAfter {
		s.mu.Unlock()
		s.bury(ctx)
		return errCrashed
	}
	s.mu.Unlock()
	if err := do(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writes++
	if s.rec {
		stored, err := store.Open(ctx, s.Records, id)
		if err != nil {
			return err
		}
		s.states = append(s.states, stored.Messages())
	}
	return nil
}

func (s *faultStore) Beat(ctx context.Context, row store.InstanceRow, ttl time.Duration) error {
	s.mu.Lock()
	s.instance = row.ID
	dead := s.crashAfter > 0 && s.writes >= s.crashAfter
	s.mu.Unlock()
	if dead {
		s.bury(ctx)
		return errCrashed
	}
	return s.Liveness.Beat(ctx, row, ttl)
}

func (s *faultStore) Create(ctx context.Context, id string, entries []record.Entry, h record.Header) error {
	return s.write(ctx, id, func() error { return s.Records.Create(ctx, id, entries, h) })
}

func (s *faultStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, h record.Header) error {
	return s.write(ctx, id, func() error { return s.Records.Append(ctx, id, after, entries, h) })
}

// TestCrashAtEveryWriteRebuildsTheLastStep checks GOALS.md O1 on the
// reference workload: the instance dies after each write a task makes, in
// turn, and another instance must rebuild exactly what that write left, with
// a Context whose prefix hash matches it, and go on.
func TestCrashAtEveryWriteRebuildsTheLastStep(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, task := range reftasks.ReferenceTasks() {
		t.Run(task.Name, func(t *testing.T) {
			t.Parallel()
			cleanMem := store.NewMemoryStore()
			clean := &faultStore{Records: cleanMem, Liveness: cleanMem, rec: true}
			if _, err := play(ctx, taskRunner(t, clean.store(), task, "clean"), task); err != nil {
				t.Fatalf("a clean play failed: %v", err)
			}
			if clean.writes < 3 {
				t.Fatalf("a play made %d writes", clean.writes)
			}
			t.Logf("%d writes, a crash after each", clean.writes)
			// Each write holds at most one more stored Message than the one
			// before (the answers repair adds are not stored): a Run is
			// written step by step, so a crash loses at most the step in
			// flight.
			for i := 1; i < len(clean.states); i++ {
				if grew := stored(clean.states[i]) - stored(clean.states[i-1]); grew > 1 {
					t.Fatalf("write %d added %d Messages at once", i+1, grew)
				}
			}
			if final, first := stored(clean.states[len(clean.states)-1]), stored(clean.states[0]); final-first < 2 {
				t.Fatalf("the play wrote %d Messages after the history", final-first)
			}
			for n := 1; n < clean.writes; n++ {
				backing := memStore()
				dying := &faultStore{Records: backing.Records, Liveness: backing.Liveness, crashAfter: n}
				dyingRunner := taskRunner(t, dying.store(), task, "dying")
				id, err := play(ctx, dyingRunner, task)
				_ = dyingRunner.Close(ctx)
				// The last write only releases the Session. A crash after the
				// one before it loses nothing of the Run, so the Run completes.
				releaseOnly := n == clean.writes-1
				if id == "" || (err == nil && !releaseOnly) || (err != nil && releaseOnly) {
					t.Fatalf("crash after write %d: the play ended with %v", n, err)
				}

				// Another instance opens the Session: it holds what the
				// n-th write left, with every Tool call answered.
				rebuilt, err := store.Open(ctx, backing.Records, id)
				if err != nil {
					t.Fatalf("crash after write %d: %v", n, err)
				}
				if got, want := shape(rebuilt.Messages()), shape(clean.states[n-1]); got != want {
					t.Fatalf("crash after write %d rebuilt\n%s\nwant\n%s", n, got, want)
				}
				next := taskRunner(t, backing, task, "next")
				report, err := next.Inspect(ctx, id, host.InspectConfig{})
				if err != nil {
					t.Fatalf("crash after write %d: inspect: %v", n, err)
				}
				referenceStore := memStore()
				reference := taskRunner(t, referenceStore, task, "reference")
				beforeID := plantRecord(t, referenceStore, task.Name, "", clean.states[n-1])
				expected, err := reference.Inspect(ctx, beforeID, host.InspectConfig{})
				_ = reference.Close(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if report.PrefixHash != expected.PrefixHash {
					t.Fatalf("crash after write %d: the rebuilt Context has prefix %s, the clean one %s", n, report.PrefixHash, expected.PrefixHash)
				}
				result, err := next.Run(ctx, host.RunRequest{SessionID: id, Prompt: task.Prompts[len(task.Prompts)-1]})
				_ = next.Close(ctx)
				if err != nil || result.Result.Status != core.RunStatusCompleted {
					t.Fatalf("crash after write %d: the next Run = %+v, %v", n, result.Result, err)
				}
			}
		})
	}
}

// An embedding service, such as a chat bot, calls a Runner in process and never
// meets HTTP. These tests read only what that caller gets back: the
// error and the RunResult.

func TestEmbeddedCallerSeesARefusalAsNotRun(t *testing.T) {
	ctx := context.Background()

	t.Run("a draining instance", func(t *testing.T) {
		r, _ := newRig(t)
		id, _ := r.seed()
		if err := r.runner.Drain(ctx); err != nil {
			t.Fatal(err)
		}
		res, err := r.runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "hello"})
		if !models.NotRun(err) {
			t.Fatalf("Run on a draining instance = %v, want an error that says not run", err)
		}
		if !models.Retryable(err) || !models.IsCode(err, host.CodeDraining) {
			t.Fatalf("Run on a draining instance = %v, want draining and retryable", err)
		}
		if res.Result.Status != "" {
			t.Fatalf("a refused Run has the status %q, want none", res.Result.Status)
		}
	})

	t.Run("a Session that does not exist", func(t *testing.T) {
		r, _ := newRig(t)
		res, err := r.runner.Run(ctx, host.RunRequest{SessionID: "missing", Prompt: "hello"})
		if !models.IsCode(err, models.CodeNotFound) || !errors.Is(err, record.ErrNotFound) {
			t.Fatalf("Run on a missing Session = %v, want not_found", err)
		}
		if !models.NotRun(err) || models.Retryable(err) || res.Result.Status != "" {
			t.Fatalf("Run on a missing Session: not run %v, retryable %v, status %q", models.NotRun(err), models.Retryable(err), res.Result.Status)
		}
	})
}

func TestEmbeddedCallerSeesALostFinalWrite(t *testing.T) {
	// A clean play counts the Run's writes. The last releases the Session; the
	// one before it ends the Run.
	clean, cleanStore := newRig(t)
	cleanID, _ := clean.seed()
	cleanStore.reset(0)
	if _, err := clean.settled(host.RunRequest{SessionID: cleanID, Prompt: "hello"}); err != nil {
		t.Fatal(err)
	}
	last := cleanStore.writes

	t.Run("the write that ends the Run fails", func(t *testing.T) {
		r, store := newRig(t)
		id, _ := r.seed()
		store.reset(last - 1)
		res, err := r.settled(host.RunRequest{SessionID: id, Prompt: "hello"})
		if res.Result.Status != core.RunStatusFailed {
			t.Fatalf("status = %q (err %v), want %q", res.Result.Status, err, core.RunStatusFailed)
		}
		if res.Result.Error == nil || !models.IsCode(res.Result.Error, models.CodeStoreFailure) {
			t.Fatalf("result error = %v, want store_failure", res.Result.Error)
		}
		if !errors.Is(err, host.ErrNotPersisted) {
			t.Fatalf("err = %v, want ErrNotPersisted", err)
		}
		if !models.Retryable(err) || models.NotRun(err) {
			t.Fatalf("a failed final write: retryable %v, not run %v, want retryable and not known to be not run", models.Retryable(err), models.NotRun(err))
		}
	})

	t.Run("only the release of the Session fails", func(t *testing.T) {
		r, store := newRig(t)
		id, _ := r.seed()
		store.reset(last)
		res, err := r.settled(host.RunRequest{SessionID: id, Prompt: "hello"})
		if err != nil || res.Result.Status != core.RunStatusCompleted || res.Result.Error != nil {
			t.Fatalf("a Run whose Events are all stored = %q, %v, %v, want completed without an error", res.Result.Status, res.Result.Error, err)
		}
		if res.FinalText == "" {
			t.Fatal("the reply is lost")
		}
	})
}
