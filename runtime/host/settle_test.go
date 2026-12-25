package host_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// settleTallyStore wraps a Store and counts Append and Beat writes.
type settleTallyStore struct {
	testkit.StoreParts

	mu      sync.Mutex
	appends int
	beats   int
}

func (s *settleTallyStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, summary record.Header) error {
	s.mu.Lock()
	s.appends++
	s.mu.Unlock()
	return s.StoreParts.Append(ctx, id, after, entries, summary)
}

func (s *settleTallyStore) Beat(ctx context.Context, row store.InstanceRow, ttl time.Duration) error {
	s.mu.Lock()
	s.beats++
	s.mu.Unlock()
	return s.StoreParts.Beat(ctx, row, ttl)
}

func (s *settleTallyStore) counts() (appends, beats int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.appends, s.beats
}

type crashedSeed struct {
	id       string
	instance string
	agent    string
	events   []core.Event
}

// seedCrashed writes a Session left open by a dead Instance with events and no Release.
func seedCrashed(t *testing.T, st store.Store, spec crashedSeed) {
	t.Helper()
	ctx := context.Background()
	opts := []record.Option{record.WithID(spec.id)}
	if spec.agent != "" {
		opts = append(opts, record.WithMetadata(map[string]string{metaAgentKey: spec.agent}))
	}
	rec := record.New(opts...)
	w, err := store.CreateWriter(ctx, st.Records, rec, spec.instance)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range spec.events {
		rec.Emit(t.Context(), e)
	}
	if err := w.Flush(ctx); err != nil {
		t.Fatal(err)
	}
}

// Settle writes nothing (neither Records nor Liveness) for a Session that
// nobody holds.
func TestSettleIdleSessionMakesNoWrites(t *testing.T) {
	t.Parallel()
	for _, kind := range storeKinds {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			open := sharedStores(t, kind)
			backing := open()

			idleID := plant(t, backing, record.WithMetadata(map[string]string{metaAgentKey: "echo"}))

			counted := &settleTallyStore{StoreParts: testkit.PartsOf(backing)}
			runner := newRunnerOn(t, testkit.AsStore(counted), profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})

			settled, err := runner.Settle(ctx, idleID)
			if err != nil || settled {
				t.Fatalf("Settle = (%v, %v), want (false, nil)", settled, err)
			}
			appends, beats := counted.counts()
			if appends != 0 || beats != 0 {
				t.Fatalf("idle Settle performed %d appends and %d beats, want 0 and 0", appends, beats)
			}
			if runner.WarmSessions() != 0 {
				t.Fatalf("WarmSessions = %d, want 0", runner.WarmSessions())
			}
		})
	}
}

// An Instance that stopped between a Run and the one that was to follow it left
// a message in the queue and its Claim. Settle drops the one and releases the
// other, and ends no Run.
func TestSettleEndsWhatADeadInstanceLeftBetweenTwoRuns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := testkit.MemStore()
	head := core.NewHeader("between", "run-1", 1)
	left := models.UserMessage("and then")
	left.ID = "left"
	seedCrashed(t, st, crashedSeed{id: "between", instance: "dead-pod", agent: "echo", events: []core.Event{
		core.RunStarted{Header: head},
		core.MessageCommitted{Header: head, Message: models.UserMessage("go"), Source: "prompt"},
		core.MessageQueued{Header: head, Message: left, Source: core.MessageSourceFollowUp},
		core.RunEnded{Header: head, Status: core.RunStatusCompleted},
	}})
	runner := newRunnerOn(t, st, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})
	if settled, err := runner.Settle(ctx, "between"); err != nil || !settled {
		t.Fatalf("Settle = (%v, %v), want (true, nil)", settled, err)
	}
	if loaded, err := st.Records.Load(ctx, "between"); err != nil || testkit.Held(loaded) {
		t.Errorf("after Settle = held(%v), %v, want it released", testkit.Held(loaded), err)
	}
	kinds := storedKinds(t, st, "between")
	if count(kinds, core.EventKindMessageDropped) != 1 || count(kinds, core.EventKindRunEnded) != 1 {
		t.Errorf("stored kinds = %v, want 1 message_dropped and the 1 run_ended of before", kinds)
	}
	if settled, err := runner.Settle(ctx, "between"); err != nil || settled {
		t.Errorf("a second Settle = (%v, %v), want (false, nil)", settled, err)
	}
}

// Settle atomically claims, interrupts, and releases a crashed Run in one
// Append without loading an AgentProfile or keeping a warm copy.
func TestSettleCrashedRunInterruptsAndReleasesOnce(t *testing.T) {
	t.Parallel()
	for _, kind := range storeKinds {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			open := sharedStores(t, kind)
			backing := open()

			head := core.NewHeader("crashed", "run-1", 1)
			seedCrashed(t, backing, crashedSeed{
				id:       "crashed",
				instance: "dead-pod",
				agent:    "removed-agent",
				events: []core.Event{
					core.RunStarted{Header: head},
					core.MessageCommitted{Header: head, Message: models.UserMessage("hello"), Source: "prompt"},
					core.ReplyPartKept{Header: head, MessageID: "m1", Text: "partial answer"},
				},
			})

			counted := &settleTallyStore{StoreParts: testkit.PartsOf(backing)}
			runner := newRunnerOn(t, testkit.AsStore(counted), profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})
			instance := instanceRecorder(t, runner)

			settled, err := runner.Settle(ctx, "crashed")
			if err != nil || !settled {
				t.Fatalf("first Settle = (%v, %v), want (true, nil)", settled, err)
			}
			appends, _ := counted.counts()
			if appends != 1 {
				t.Fatalf("Settle performed %d appends, want 1 atomic claim+settle+release write", appends)
			}
			if runner.WarmSessions() != 0 {
				t.Fatalf("WarmSessions = %d, want 0", runner.WarmSessions())
			}
			if loaded, err := backing.Records.Load(ctx, "crashed"); err != nil || testkit.Held(loaded) {
				t.Fatalf("Record after Settle = held(%v), err=%v; want released", testkit.Held(loaded), err)
			}

			doc, err := runner.Record(ctx, "crashed")
			if err != nil {
				t.Fatal(err)
			}
			if len(doc.Runs) != 1 || doc.Runs[0].Status != core.RunStatusFailed || doc.Runs[0].Error != "interrupted" {
				t.Fatalf("Runs after Settle = %+v, want 1 failed/interrupted Run", doc.Runs)
			}
			if !instance.Wait(testkit.HangLimit, func(e core.Event) bool {
				ended, ok := e.(core.RunEnded)
				return ok && ended.RunID == "run-1" && ended.Cause == "interrupted"
			}) {
				t.Fatalf("Instance stream did not receive interrupted RunEnded: %v", instance.Kinds())
			}

			// A second Settle is a zero-write no-op.
			settled, err = runner.Settle(ctx, "crashed")
			if err != nil || settled {
				t.Fatalf("second Settle = (%v, %v), want (false, nil)", settled, err)
			}
			afterAppends, _ := counted.counts()
			if afterAppends != appends {
				t.Fatalf("second Settle wrote %d additional appends, want 0", afterAppends-appends)
			}
		})
	}
}

// A crash right after a mid-Run compaction Checkpoint leaves no RunStarted
// after the Checkpoint, only CompactionEnded.Running; Settle still detects and
// settles it.
func TestSettleMidRunCompactionCrash(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := testkit.MemStore()

	head := core.NewHeader("mid-compact", "run-mid", 2)
	seedCrashed(t, st, crashedSeed{
		id:       "mid-compact",
		instance: "dead-pod",
		agent:    "echo",
		events: []core.Event{
			core.CompactionEnded{
				Header:   head,
				Why:      core.CompactionWhyOverflow,
				Running:  "run-mid",
				Instance: "dead-pod",
				Epoch:    1,
				Messages: []models.Message{models.UserMessage("compact summary")},
			},
		},
	})

	counted := &settleTallyStore{StoreParts: testkit.PartsOf(st)}
	runner := newRunnerOn(t, testkit.AsStore(counted), profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})

	settled, err := runner.Settle(ctx, "mid-compact")
	if err != nil || !settled {
		t.Fatalf("Settle after mid-Run compaction = (%v, %v), want (true, nil)", settled, err)
	}
	if loaded, err := st.Records.Load(ctx, "mid-compact"); err != nil || testkit.Held(loaded) {
		t.Fatalf("Session after settle = held(%v), err=%v; want released", testkit.Held(loaded), err)
	}
	kinds := storedKinds(t, st, "mid-compact")
	if count(kinds, core.EventKindRunEnded) != 1 || count(kinds, core.EventKindSessionReleased) != 1 {
		t.Fatalf("stored kinds = %v, want 1 run_ended and 1 session_released", kinds)
	}

	appendsBefore, _ := counted.counts()
	settled, err = runner.Settle(ctx, "mid-compact")
	if err != nil || settled {
		t.Fatalf("second Settle = (%v, %v), want (false, nil)", settled, err)
	}
	appendsAfter, _ := counted.counts()
	if appendsAfter != appendsBefore {
		t.Fatalf("second Settle performed %d appends, want 0", appendsAfter-appendsBefore)
	}
}

// Settle returns (false, nil) without blocking when a Run is active locally,
// and returns not_writer with the writer's address (and zero writes) when
// another live Instance holds the Session.
func TestSettleRespectsLiveLocalAndRemoteWriters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := testkit.MemStore()
	model := newStagedModel(false, "done")
	const address = "http://writer-a.example:8080"

	a := messageRunner(t, st, "writer-a", address, model)
	countedB := &settleTallyStore{StoreParts: testkit.PartsOf(st)}
	b := messageRunner(t, testkit.AsStore(countedB), "reader-b", "", testkit.EchoModel{})

	created, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	done := startRun(t, a, created.ID, "working")
	release := sync.OnceFunc(func() { close(model.release[0]) })
	defer release()
	waitCall(t, model, 0)

	// Local Runner must return (false, nil) immediately while its Run is live.
	didSettle, err := a.Settle(ctx, created.ID)
	if err != nil || didSettle {
		t.Fatalf("local Settle during active Run = (%v, %v), want (false, nil)", didSettle, err)
	}

	// Remote Runner must return not_writer with A's address and perform 0 writes.
	didSettle, err = b.Settle(ctx, created.ID)
	if didSettle || !models.IsCode(err, host.CodeNotWriter) || !models.NotRun(err) || !models.Retryable(err) {
		t.Fatalf("remote Settle = (%v, %v), want (false, not_writer/not-run/retryable)", didSettle, err)
	}
	if got, ok := host.WriterOf(err); !ok || got != address {
		t.Fatalf("WriterOf = (%q, %v), want (%q, true)", got, ok, address)
	}
	appends, beats := countedB.counts()
	if appends != 0 || beats != 0 {
		t.Fatalf("remote Settle on live holder performed %d appends and %d beats, want 0 and 0", appends, beats)
	}

	release()
	if got := settled(t, done); got.Result.Status != core.RunStatusCompleted {
		t.Fatalf("A's Run status = %s, want completed", got.Result.Status)
	}
}

// Two Instances racing to Settle the same crashed Session both succeed with no
// error: exactly one settles the Run and the other sees it already settled.
func TestSettleConcurrentInstancesSettleExactlyOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := testkit.MemStore()
	a := newRunnerOn(t, st, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})
	b := newRunnerOn(t, st, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})

	for i := range 20 {
		id := "race-" + string(rune('a'+i))
		head := core.NewHeader(models.SessionID(id), "run-1", 1)
		seedCrashed(t, st, crashedSeed{
			id:       id,
			instance: "dead-pod",
			agent:    "echo",
			events: []core.Event{
				core.RunStarted{Header: head},
				core.MessageCommitted{Header: head, Message: models.UserMessage("hi"), Source: "prompt"},
			},
		})
		start := make(chan struct{})
		type outcome struct {
			settled bool
			err     error
		}
		results := make(chan outcome, 2)
		for _, r := range []*host.Runner{a, b} {
			go func(runner *host.Runner) {
				<-start
				ok, err := runner.Settle(ctx, id)
				results <- outcome{settled: ok, err: err}
			}(r)
		}
		close(start)

		settledCount := 0
		for range 2 {
			res := <-results
			if res.err != nil {
				t.Fatalf("round %d: Settle error = %v", i, res.err)
			}
			if res.settled {
				settledCount++
			}
		}
		if settledCount != 1 {
			t.Fatalf("round %d: %d instances reported settled, want 1", i, settledCount)
		}
		if n := count(storedKinds(t, st, id), core.EventKindRunEnded); n != 1 {
			t.Fatalf("round %d: %d run_ended Events stored, want 1", i, n)
		}
		if loaded, err := st.Records.Load(ctx, id); err != nil || testkit.Held(loaded) {
			t.Fatalf("round %d: Session still held after race settle (err=%v)", i, err)
		}
	}
}

// Missing Session, canceled context, draining Runner, and closed Runner are
// refused cleanly without modifying the Record.
func TestSettleRefusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := testkit.MemStore()
	head := core.NewHeader("crashed", "run-1", 1)
	seedCrashed(t, st, crashedSeed{
		id:       "crashed",
		instance: "dead-pod",
		agent:    "echo",
		events:   []core.Event{core.RunStarted{Header: head}},
	})
	counted := &settleTallyStore{StoreParts: testkit.PartsOf(st)}
	runner := newRunnerOn(t, testkit.AsStore(counted), profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})

	if settled, err := runner.Settle(ctx, "missing"); settled || !errors.Is(err, record.ErrNotFound) {
		t.Fatalf("Settle(missing) = (%v, %v), want (false, ErrNotFound)", settled, err)
	}
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if settled, err := runner.Settle(canceledCtx, "crashed"); settled || !errors.Is(err, context.Canceled) {
		t.Fatalf("Settle(canceled) = (%v, %v), want (false, context.Canceled)", settled, err)
	}
	if err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if settled, err := runner.Settle(ctx, "crashed"); settled || !errors.Is(err, host.ErrDraining) {
		t.Fatalf("Settle(draining) = (%v, %v), want (false, ErrDraining)", settled, err)
	}

	// Closed (non-draining) Runner refuses settling a crashed Session.
	closedRunner := newRunnerOn(t, testkit.AsStore(counted), profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})
	if err := closedRunner.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if settled, err := closedRunner.Settle(ctx, "crashed"); settled || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("Settle(closed) = (%v, %v), want (false, conflict/closed)", settled, err)
	}
	if appends, _ := counted.counts(); appends != 0 {
		t.Fatalf("refused Settle calls performed %d appends, want 0", appends)
	}
}

// If a Session is deleted and recreated remotely with the same ID and a
// shorter crashed log, Settle must not trust a stale warm copy whose Writer
// head is ahead of the replacement log.
func TestSettleDetectsCrashedReplacementSessionDespiteWarmCopy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := testkit.MemStore()
	runner := newRunnerOn(t, st, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})

	const id = "reused"
	if _, err := runner.CreateSession(ctx, host.CreateSessionRequest{ID: id, Agent: "echo"}); err != nil {
		t.Fatal(err)
	}
	for _, msg := range []string{"turn one", "turn two", "turn three"} {
		if _, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: msg}); err != nil {
			t.Fatal(err)
		}
	}
	if runner.WarmSessions() == 0 {
		t.Fatal("expected warm copy before remote replacement")
	}

	// Simulate another Instance deleting the Session and recreating it with a
	// shorter log whose first Run crashed.
	if err := st.Records.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	head := core.NewHeader(id, "run-replacement", 1)
	seedCrashed(t, st, crashedSeed{
		id:       id,
		instance: "dead-pod",
		agent:    "echo",
		events:   []core.Event{core.RunStarted{Header: head}},
	})

	settled, err := runner.Settle(ctx, id)
	if err != nil || !settled {
		t.Fatalf("Settle(reused) = (%v, %v), want (true, nil)", settled, err)
	}
	doc, err := runner.Record(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Runs) != 1 || doc.Runs[0].RunID != "run-replacement" || doc.Runs[0].Status != core.RunStatusFailed {
		t.Fatalf("replacement Runs after Settle = %+v, want failed run-replacement", doc.Runs)
	}
}
