package host_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// noticeKinds lists the notice Events of a Session in order, as "kind:label".
func noticeEvents(t *testing.T, runner *host.Runner, id string) (queued []core.NoticeQueued, committed []core.NoticeCommitted) {
	t.Helper()
	events, err := runner.Events(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		switch e := event.(type) {
		case core.NoticeQueued:
			queued = append(queued, e)
		case core.NoticeCommitted:
			committed = append(committed, e)
		}
	}
	return queued, committed
}

func noticeText(label, text string) string {
	return `notice:<system:` + label + `>` + text + `</system:` + label + `>`
}

// A notice sent to a Run goes in right before its next model call, together
// with a Steer and in the order they arrived, and the Event that reports it
// committed names the one that reported it queued.
func TestANoticeReachesARunAtItsNextModelCall(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := newStagedModel(false, "first", "second")
	runner := messageRunner(t, testkit.MemStore(), "instance-a", "", model)
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})

	done := startRun(t, runner, s.ID, "hello")
	waitCall(t, model, 0)
	notice, err := runner.Notice(ctx, host.NoticeRequest{SessionID: s.ID, Kind: "order_update", Text: "Order 42 was delivered."})
	if err != nil || notice.Number == 0 || notice.MessageID == "" {
		t.Fatalf("Notice = %+v, %v", notice, err)
	}
	if _, err := runner.Send(ctx, host.MessageRequest{SessionID: s.ID, Text: "prefer metric"}); err != nil {
		t.Fatal(err)
	}
	close(model.release[0])
	waitCall(t, model, 1)
	want := []string{"user:hello", "assistant:first", noticeText("order_update", "Order 42 was delivered."), "user:prefer metric"}
	if got := texts(model.request(1)); !equal(got, want) {
		t.Fatalf("second request = %v, want %v", got, want)
	}
	close(model.release[1])
	settled(t, done)

	queued, committed := noticeEvents(t, runner, s.ID)
	if len(queued) != 1 || len(committed) != 1 || queued[0].Number != notice.Number || committed[0].Queued != notice.Number {
		t.Fatalf("notice_queued %+v, notice_committed %+v; the commit must name queue entry %d", queued, committed, notice.Number)
	}
	if said := queued[0].Message; said.Notice.Kind != "order_update" || said.Notice.Source != models.NoticeSourceService || string(said.ID) != notice.MessageID {
		t.Fatalf("notice_queued = %+v", queued[0])
	}
}

// A notice sent while no Run is going starts no Run, and waits for the next
// one, where it goes in after the prompt. A notice that arrives as a Run
// settles keeps no Run going, and waits the same way.
func TestANoticeBetweenRunsWaitsForTheNextRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := newStagedModel(false, "first", "second", "third")
	close(model.release[1])
	close(model.release[2])
	runner := messageRunner(t, testkit.MemStore(), "instance-a", "", model)
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})

	// No Run going: the notice is stored and starts nothing.
	notice, err := runner.Notice(ctx, host.NoticeRequest{SessionID: s.ID, Kind: "k", Text: "idle one"})
	if err != nil || notice.Number == 0 {
		t.Fatalf("Notice = %+v, %v", notice, err)
	}
	if runner.ActiveRuns() != 0 || len(transcriptOf(t, runner, s.ID)) != 0 {
		t.Fatal("a notice started a Run or entered the Transcript")
	}
	// A Run going: the notice arrives while its only model call is in flight.
	done := startRun(t, runner, s.ID, "hello")
	waitCall(t, model, 0)
	if _, err := runner.Notice(ctx, host.NoticeRequest{SessionID: s.ID, Kind: "k", Text: "late one"}); err != nil {
		t.Fatal(err)
	}
	close(model.release[0])
	settled(t, done)
	// The first notice went in after the prompt; the late one is still waiting.
	if got := texts(model.request(0)); !equal(got, []string{"user:hello", noticeText("k", "idle one")}) {
		t.Fatalf("first request = %v", got)
	}
	if model.calls != 1 {
		t.Fatalf("model calls = %d: a notice kept the Run going", model.calls)
	}
	result, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "again"})
	if err != nil || result.Result.Status != core.RunStatusCompleted {
		t.Fatalf("Run = %+v, %v", result, err)
	}
	want := []string{"user:hello", noticeText("k", "idle one"), "assistant:first", "user:again", noticeText("k", "late one")}
	if got := texts(model.request(1)); !equal(got, want) {
		t.Fatalf("second request = %v, want %v", got, want)
	}
	queued, committed := noticeEvents(t, runner, s.ID)
	if len(queued) != 2 || len(committed) != 2 {
		t.Fatalf("notice_queued %d, notice_committed %d, want 2 and 2", len(queued), len(committed))
	}
	for i, c := range committed {
		if c.Queued != queued[i].Number {
			t.Errorf("commit %d names %d, queued as %d", i, c.Queued, queued[i].Number)
		}
	}
}

// What a service puts beside the words of a notice waits with it, also in a
// fork, and is committed with it. The model reads the words alone.
func TestANoticeKeepsWhatItSaysToAProgram(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := testkit.NewFakeModel(testkit.Text("ok"), testkit.Text("ok"))
	runner := messageRunner(t, testkit.MemStore(), "instance-a", "", model)
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	fact := map[string]string{"order": "42"}
	parts := []models.ContentPart{{Kind: models.ContentKindText, Text: "Order 42 "}, {Kind: models.ContentKindText, Text: "was delivered.", Metadata: fact}}
	if _, err := runner.Notice(ctx, host.NoticeRequest{SessionID: s.ID, Kind: "order_update", Parts: parts}); err != nil {
		t.Fatal(err)
	}
	fact["order"] = "changed since"
	child, err := runner.Fork(ctx, host.ForkRequest{SessionID: s.ID, Clone: true})
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{s.ID, child.ID} {
		runOn(t, runner, id, "hello")
		if got := texts(model.Requests()[i].Messages); !equal(got, []string{"user:hello", noticeText("order_update", "Order 42 was delivered.")}) {
			t.Errorf("request %d = %v", i, got)
		}
		_, committed := noticeEvents(t, runner, id)
		if len(committed) != 1 || len(committed[0].Message.Parts) != 2 || committed[0].Message.Parts[1].Metadata["order"] != "42" {
			t.Errorf("Session %d committed %+v, want the fact as it was sent", i, committed)
		}
	}
}

func TestNoticeRefusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	runner := messageRunner(t, testkit.MemStore(), "instance-a", "", testkit.EchoModel{})
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	for name, request := range map[string]host.NoticeRequest{
		"no session": {Kind: "k", Text: "t"},
		"no kind":    {SessionID: s.ID, Text: "t"},
		"reserved":   {SessionID: s.ID, Kind: core.NoticeTimeAway, Text: "t"},
		"not a name": {SessionID: s.ID, Kind: "order update", Text: "t"},
		"no text":    {SessionID: s.ID, Kind: "k", Text: " "},
		"empty part": {SessionID: s.ID, Kind: "k", Parts: []models.ContentPart{{Kind: models.ContentKindText}}},
		"an image":   {SessionID: s.ID, Kind: "k", Parts: []models.ContentPart{{Kind: models.ContentKindImage, Data: []byte("x")}}},
		"both forms": {SessionID: s.ID, Kind: "k", Text: "t", Parts: models.UserMessage("t").Parts},
	} {
		if _, err := runner.Notice(ctx, request); !models.IsCode(err, models.CodeInvalidArgument) || !models.NotRun(err) {
			t.Errorf("%s: Notice = %v, want invalid_argument, not run", name, err)
		}
	}
	if _, err := runner.Notice(ctx, host.NoticeRequest{SessionID: "missing", Kind: "k", Text: "t"}); !models.IsCode(err, models.CodeNotFound) {
		t.Errorf("Notice to a missing Session = %v, want not_found", err)
	}
}

// A notice for a Run going on another instance is answered not_writer with
// the writer's address, as a message is; the writer takes its own.
func TestANoticeForARunOnAnotherInstanceIsNotWriter(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := testkit.MemStore()
	model := newStagedModel(false, "first")
	a := messageRunner(t, store, "instance-a", "http://instance-a.example:8080", model)
	b := messageRunner(t, store, "instance-b", "http://instance-b.example:8080", testkit.EchoModel{})
	s, _ := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})

	done := startRun(t, a, s.ID, "hello")
	waitCall(t, model, 0)
	_, err := b.Notice(ctx, host.NoticeRequest{SessionID: s.ID, Kind: "k", Text: "from b"})
	if !models.IsCode(err, host.CodeNotWriter) || !models.NotRun(err) || !models.Retryable(err) {
		t.Fatalf("Notice = %v; want not_writer, not run, retryable", err)
	}
	if address, ok := host.WriterOf(err); !ok || address != "http://instance-a.example:8080" {
		t.Fatalf("writer = %q, %v", address, ok)
	}
	if _, err := a.Notice(ctx, host.NoticeRequest{SessionID: s.ID, Kind: "k", Text: "from a"}); err != nil {
		t.Fatal(err)
	}
	close(model.release[0])
	settled(t, done)
}

// A notice that found no Run is in the Record, not in the memory of the
// instance that took it: after that instance is gone, the Session's next Run on
// another one still gets it, after the prompt, and commits it once.
func TestANoticeBetweenRunsOutlivesItsInstance(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	stores := map[string]func(t *testing.T) store.Store{
		"memory": func(*testing.T) store.Store { return testkit.MemStore() },
		"file": func(t *testing.T) store.Store {
			t.Helper()
			st, err := store.NewFileStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			return testkit.AsStore(st)
		},
	}
	for name, newStore := range stores {
		t.Run(name, func(t *testing.T) {
			st := newStore(t)
			first, err := host.New(host.Config{
				Store: st, Instance: "first", Heartbeat: steadyLiveness,
				Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo",
			})
			if err != nil {
				t.Fatal(err)
			}
			s, _ := first.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
			notice, err := first.Notice(ctx, host.NoticeRequest{SessionID: s.ID, Kind: "order_update", Text: "Order 42 was delivered."})
			if err != nil || notice.Number == 0 {
				t.Fatalf("Notice = %+v, %v", notice, err)
			}
			if err := first.Close(ctx); err != nil {
				t.Fatal(err)
			}

			model := testkit.NewFakeModel(testkit.Text("one"), testkit.Text("two"))
			second := runnerOf(t, host.Config{
				Store: st, Instance: "second", Heartbeat: steadyLiveness,
				Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: model}), DefaultAgent: "echo",
			})
			runOn(t, second, s.ID, "hello")
			request, _ := model.LastRequest()
			if got := texts(request.Messages); !equal(got, []string{"user:hello", noticeText("order_update", "Order 42 was delivered.")}) {
				t.Fatalf("request = %v", got)
			}
			// It was committed, so the Run after it does not carry it twice.
			runOn(t, second, s.ID, "again")
			request, _ = model.LastRequest()
			if got := texts(request.Messages); len(got) != 4 || got[3] != "user:again" {
				t.Fatalf("second request = %v", got)
			}
		})
	}
}

// A Stop ends the Run's work, not a notice: one the stopped Run did not take
// waits for the next Run.
func TestANoticeLeftByAStoppedRunWaitsForTheNextRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := newStagedModel(true, "", "after the stop")
	close(model.release[1])
	runner := messageRunner(t, testkit.MemStore(), "instance-a", "", model)
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})

	done := make(chan host.RunResponse, 1)
	go func() {
		result, _ := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "hello"})
		done <- result
	}()
	waitCall(t, model, 0)
	if _, err := runner.Notice(ctx, host.NoticeRequest{SessionID: s.ID, Kind: "k", Text: "kept"}); err != nil {
		t.Fatal(err)
	}
	if err := runner.AbortSession(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if result := settled(t, done); result.Result.Status != core.RunStatusCanceled {
		t.Fatalf("the Run = %+v, want canceled", result.Result)
	}
	runOn(t, runner, s.ID, "next")
	if got := texts(model.request(1)); got[len(got)-2] != "user:next" || got[len(got)-1] != noticeText("k", "kept") {
		t.Fatalf("request = %v, want the notice after the prompt", got)
	}
}

// A notice is stored before the Session is released, so a release that fails
// does not undo it: a caller told of a failure would send it again.
func TestANoticeThatIsStoredIsNoFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := &failOnceStore{StoreParts: testkit.PartsOf(testkit.MemStore()), failKind: core.EventKindSessionReleased}
	runner := instanceRunner(t, testkit.AsStore(st), "instance-a", testkit.EchoModel{}, steadyLiveness)
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	st.armed.Store(true)
	notice, err := runner.Notice(ctx, host.NoticeRequest{SessionID: s.ID, Kind: "k", Text: "once"})
	if err != nil || !st.hit.Load() {
		t.Fatalf("Notice = %+v, %v (release failed: %v), want its number", notice, err, st.hit.Load())
	}
	if queued, _ := noticeEvents(t, runner, s.ID); len(queued) != 1 || queued[0].Number != notice.Number {
		t.Fatalf("notice_queued = %+v, want the one Notice returned, %d", queued, notice.Number)
	}
}

// failOnceStore fails the first Append, once armed, that writes an Entry of the
// kind in failKind. The Store recovers at once.
type failOnceStore struct {
	testkit.StoreParts

	failKind core.EventKind
	armed    atomic.Bool
	hit      atomic.Bool
}

func (s *failOnceStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, info record.Header) error {
	if s.armed.Load() {
		for _, e := range entries {
			if e.Kind == s.failKind && s.hit.CompareAndSwap(false, true) {
				return errors.New("injected transient store failure")
			}
		}
	}
	return s.StoreParts.Append(ctx, id, after, entries, info)
}

// Every exit that holds a Claim must have the repair give it back when a write
// of that exit failed, whatever the write was: a step of a Run, the release
// itself, a compaction, a notice, a tool's activation. The Instance stays
// healthy and renews its Liveness row, so nothing else would end the Claim, and
// another Instance would find the Session busy for good.
func TestAFailedWriteOfAnyExitIsRepaired(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		kind core.EventKind
		// act runs the exit under test, after the fault is armed.
		act func(ctx context.Context, t *testing.T, r *host.Runner, id string)
	}{
		{"a step of a Run", core.EventKindReplyStarted, func(ctx context.Context, t *testing.T, r *host.Runner, id string) {
			t.Helper()
			if _, err := r.Run(ctx, host.RunRequest{SessionID: id, Prompt: "first"}); err == nil {
				t.Fatal("the Run did not see the fault")
			}
		}},
		{"the release of a Run that could not start", core.EventKindSessionReleased, func(ctx context.Context, t *testing.T, r *host.Runner, id string) {
			t.Helper()
			if _, err := r.Run(ctx, host.RunRequest{SessionID: id, Agent: "nope", Prompt: "x"}); !errors.Is(err, host.ErrUnknownAgent) {
				t.Fatalf("err = %v, want ErrUnknownAgent", err)
			}
		}},
		{"a compaction", core.EventKindCompactionStarted, func(ctx context.Context, t *testing.T, r *host.Runner, id string) {
			t.Helper()
			if _, err := r.Compact(ctx, id, compaction.CompactConfig{KeepMessages: 1}); err == nil {
				t.Fatal("Compact did not see the fault")
			}
		}},
		{"a notice", core.EventKindNoticeQueued, func(ctx context.Context, t *testing.T, r *host.Runner, id string) {
			t.Helper()
			if _, err := r.Notice(ctx, host.NoticeRequest{SessionID: id, Kind: "k", Text: "t"}); err == nil {
				t.Fatal("Notice did not see the fault")
			}
		}},
		{"a tool's activation", core.EventKindMetadataChanged, func(ctx context.Context, t *testing.T, r *host.Runner, id string) {
			t.Helper()
			if _, err := r.SetToolActive(ctx, id, testkit.DemoToolID, false); err == nil {
				t.Fatal("SetToolActive did not see the fault")
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			base := testkit.MemStore()
			faulty := &failOnceStore{StoreParts: testkit.PartsOf(base), failKind: tc.kind}
			profiles := registry(t, profile.AgentProfile{Name: "echo", Model: testkit.DemoModel{}, Tools: []models.Tool{testkit.DemoEchoTool()}})
			// The Instance's time is the test's own, so a machine that stalls
			// cannot let its row expire, which would end the Claim instead.
			clock := newFakeClock()
			liveness := host.Heartbeat{TTL: 24 * time.Hour, Wait: 30 * time.Millisecond}
			a := runnerOf(t, host.WithClock(host.Config{Store: testkit.AsStore(faulty), Profiles: profiles, DefaultAgent: "echo", Warm: host.WarmPolicy{TTL: -1}, Heartbeat: liveness}, clock))
			b := runnerOf(t, host.Config{Store: base, Profiles: profiles, DefaultAgent: "echo", Warm: host.WarmPolicy{TTL: -1}, Heartbeat: liveness})

			rec, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
			if err != nil {
				t.Fatal(err)
			}
			// Some history to compact.
			for _, prompt := range []string{"one", "two"} {
				if _, err := a.Run(ctx, host.RunRequest{SessionID: rec.ID, Prompt: prompt}); err != nil {
					t.Fatal(err)
				}
			}
			faulty.armed.Store(true)
			tc.act(ctx, t, a, rec.ID)
			if !faulty.hit.Load() {
				t.Fatal("the fault was not exercised")
			}
			clock.Advance(liveness.TTL / 2)
			if loaded, err := base.Records.Load(ctx, rec.ID); err != nil || testkit.Held(loaded) {
				t.Fatalf("the repair left the Session busy (load: %v)", err)
			}
			if _, err := b.Run(ctx, host.RunRequest{SessionID: rec.ID, Prompt: "on the other instance"}); err != nil {
				t.Fatalf("the other Instance cannot run the Session: %v", err)
			}
		})
	}
}
