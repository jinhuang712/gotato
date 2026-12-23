package harness

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// gates is a model whose call n waits for open(n), then gives answers[n];
// a call past the answers gives "extra" at once.
type gates struct {
	mu      sync.Mutex
	chans   []chan struct{}
	answers []func() (testkit.Script, error)
	calls   int
}

func newGates(answers ...func() (testkit.Script, error)) *gates {
	g := &gates{answers: answers}
	for range answers {
		g.chans = append(g.chans, make(chan struct{}))
	}
	return g
}

func (g *gates) open(n int) { close(g.chans[n]) }

func (g *gates) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls
}

func (g *gates) model() *testkit.FuncModel {
	return testkit.NewFuncModel(func(ctx context.Context, _ models.ModelRequest) (testkit.Script, error) {
		g.mu.Lock()
		n := g.calls
		g.calls++
		g.mu.Unlock()
		if n >= len(g.answers) {
			return testkit.Text("extra"), nil
		}
		select {
		case <-g.chans[n]:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return g.answers[n]()
	})
}

func answer(s string) func() (testkit.Script, error) {
	return func() (testkit.Script, error) { return testkit.Text(s), nil }
}

func refuse() func() (testkit.Script, error) {
	return func() (testkit.Script, error) { return nil, errors.New("the provider said no") }
}

// withModel makes the rig run on model.
func withModel(model models.Model) func(*testConfig) {
	return func(cfg *testConfig) {
		cfg.NewModel = func(string, string) (models.Model, error) { return model, nil }
	}
}

// send posts a message and returns the status and the answer.
func (r *rig) send(id, kind, text string) (int, contract.Sent) {
	var sent contract.Sent
	status := r.do(http.MethodPost, path(contract.RouteMessages, id), contract.Message{Kind: kind, Text: text}, &sent)
	return status, sent
}

// A message that waits is taken back with its text, once.
func TestAQueuedMessageIsTakenBack(t *testing.T) {
	t.Parallel()
	g := newGates(answer("one"))
	r := newRig(t, nil, withModel(g.model()))
	s := r.create(t.TempDir())
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "p1"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	testkit.Eventually(t, "the model call", func() bool { return g.count() == 1 })
	_, sent := r.send(s.ID, contract.MessageFollowUp, "and then")
	back := strings.Replace(path(contract.RouteMessage, s.ID), "{message}", sent.MessageID, 1)
	var got contract.Withdrawn
	if status := r.do(http.MethodDelete, back, nil, &got); status != http.StatusOK || got.Text != "and then" {
		t.Errorf("take back = %d %+v", status, got)
	}
	if status := r.do(http.MethodDelete, back, nil, nil); status != http.StatusConflict {
		t.Errorf("take back twice = %d, want 409", status)
	}
	g.open(0)
	testkit.Eventually(t, "the run's end", func() bool { return !r.session(s.ID).Running })
	if g.count() != 1 {
		t.Errorf("%d model calls, want the one", g.count())
	}
}

// While a Run the runtime started by itself is in flight (a Run failed with a
// FollowUp queued), the Session is listed as running, and a Steer, FollowUp or
// Interrupt sent then is queued into that Run at once and committed there with
// its own source; once it ends, a Prompt sent at once is admitted.
func TestAMessageReachesARunTheRuntimeStarted(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{contract.MessageSteer, contract.MessageFollowUp, contract.MessageInterrupt} {
		t.Run(kind, func(t *testing.T) {
			g := newGates(refuse(), answer("two"), answer("three"))
			r := newRig(t, nil, withModel(g.model()))
			s := r.create(t.TempDir())
			if status, _ := r.prompt(s.ID, contract.Prompt{Text: "p1"}); status != http.StatusAccepted {
				t.Fatalf("prompt = %d", status)
			}
			testkit.Eventually(t, "the first model call", func() bool { return g.count() == 1 })
			if status, sent := r.send(s.ID, contract.MessageFollowUp, "f1"); status != http.StatusAccepted || !sent.Queued {
				t.Fatalf("follow-up during the first run = %d %+v, want queued", status, sent)
			}
			g.open(0)
			testkit.Eventually(t, "the following run's model call", func() bool { return g.count() == 2 })
			testkit.Eventually(t, "the following run listed as running", func() bool { return r.session(s.ID).Running })

			type reply struct {
				status int
				sent   contract.Sent
			}
			done := make(chan reply, 1)
			go func() {
				status, sent := r.send(s.ID, kind, "for the run in flight")
				done <- reply{status, sent}
			}()
			var got reply
			select {
			case got = <-done:
			case <-time.After(testkit.HangLimit):
				t.Fatalf("the %s sent during the following run got no answer", kind)
			}
			if got.status != http.StatusAccepted || !got.sent.Queued || got.sent.MessageID == "" {
				t.Fatalf("%s during the following run = %d %+v, want queued", kind, got.status, got.sent)
			}
			g.open(1)
			g.open(2)
			testkit.Eventually(t, "the following run to complete", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
			if status, body := r.prompt(s.ID, contract.Prompt{Text: "next"}); status != http.StatusAccepted {
				t.Fatalf("prompt at once after the last run = %d %s", status, body)
			}
			testkit.Eventually(t, "the prompt's run to complete", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 2 })
			testkit.Eventually(t, "not running", func() bool { return !r.session(s.ID).Running })

			var runs []models.RunID
			var committed *core.MessageCommitted
			for _, event := range r.storedOf(s.ID) {
				switch e := event.(type) {
				case core.RunStarted:
					runs = append(runs, e.RunID)
				case core.MessageCommitted:
					if string(e.Message.ID) == got.sent.MessageID {
						committed = &e
					}
				}
			}
			if len(runs) != 3 {
				t.Fatalf("%d runs, want the first, the one that followed and the prompt's", len(runs))
			}
			if committed == nil || committed.RunID != runs[1] || committed.Source != core.MessageSource(kind) {
				t.Fatalf("the %s was committed as %+v, want in run %s with source %s", kind, committed, runs[1], kind)
			}
		})
	}
}

// The launch and the watch read the same Runs in two streams, in any order: a
// run_ended or a run_started read late never clears or takes the mark of the
// Run in flight.
func TestALateRunEventKeepsTheRunInFlight(t *testing.T) {
	t.Parallel()
	h := newRig(t, testkit.NewFakeModel(), nil).h
	running := func() models.RunID {
		h.ledger.mu.Lock()
		defer h.ledger.mu.Unlock()
		run, ok := h.ledger.running["s"]
		if !ok {
			return "-"
		}
		return run
	}
	steps := []struct {
		what string
		do   func()
		want models.RunID
	}{
		{"a launch reserves", func() { _ = h.reserve("s"); t.Cleanup(h.ledger.wg.Done) }, ""},
		{"the watch reads run_ended of an older Run", func() { h.runEnded("s", "r0") }, ""},
		{"the watch reads run_started", func() { h.runStarted("s", "r1") }, "r1"},
		{"the launch reads run_started", func() { h.runStarted("s", "r1") }, "r1"},
		{"the watch reads run_ended", func() { h.runEnded("s", "r1") }, "-"},
		{"the watch reads the following run_started", func() { h.runStarted("s", "r2") }, "r2"},
		{"the launch reads run_ended late", func() { h.runEnded("s", "r1") }, "r2"},
		{"a run_started of an ended Run is read late", func() { h.runStarted("s", "r1") }, "r2"},
		{"the following Run ends", func() { h.runEnded("s", "r2") }, "-"},
	}
	for _, step := range steps {
		step.do()
		if got := running(); got != step.want {
			t.Fatalf("after %s: running = %q, want %q", step.what, got, step.want)
		}
	}
}

// A tool of a Run reads the facts of its Session while the launch writes what
// the Run changed. The race detector fails the test when the two are not kept
// apart.
func TestFactsAreReadWhileARunIsAdmitted(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(), nil)
	id := r.create(t.TempDir()).ID
	var admitting sync.WaitGroup
	admitting.Go(func() {
		for range 100 {
			r.h.admitted(id, "a/model", "", nil)
		}
	})
	for range 100 {
		if _, err := r.h.facts(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}
	admitting.Wait()
}

// While a follow-on Run executes under the primary Run's admission, Harness
// retains admission ownership so a competing prompt receives 409 busy without
// clobbering the pinned workspace or double-pinning.
func TestFollowOnRunHoldsAdmissionAgainstConcurrentPrompt(t *testing.T) {
	t.Parallel()
	g := newGates(refuse(), answer("follow-done"))
	var mu sync.Mutex
	var pins []string
	r := newRig(t, nil, func(cfg *testConfig) {
		cfg.NewModel = func(string, string) (models.Model, error) { return g.model(), nil }
		cfg.Pin = func(_ models.SessionID, _ string) (func(), error) {
			mu.Lock()
			pins = append(pins, "pin")
			mu.Unlock()
			return func() {
				mu.Lock()
				pins = append(pins, "release")
				mu.Unlock()
			}, nil
		}
	})
	s := r.create(t.TempDir())
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "p1"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	testkit.Eventually(t, "first call", func() bool { return g.count() == 1 })
	if status, sent := r.send(s.ID, contract.MessageFollowUp, "f1"); status != http.StatusAccepted || !sent.Queued {
		t.Fatalf("follow-up = %d %+v", status, sent)
	}
	g.open(0)
	testkit.Eventually(t, "follow-on model call", func() bool { return g.count() == 2 })

	if !r.h.isAdmitted(s.ID) {
		t.Fatal("admission released before follow-on Run ended")
	}
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "intruder"}); status != http.StatusConflict || code != string(models.CodeBusy) {
		t.Fatalf("competing prompt during follow-on = %d %s, want 409 busy", status, code)
	}
	g.open(1)
	testkit.Eventually(t, "admission released", func() bool { return !r.h.isAdmitted(s.ID) && r.h.Leases().Runs == 0 })

	mu.Lock()
	defer mu.Unlock()
	if len(pins) != 2 || pins[0] != "pin" || pins[1] != "release" {
		t.Fatalf("pins = %q, want [pin release]", pins)
	}
}

// Calling Harness.Close directly (without Drain) stops an in-flight follow-on
// Run promptly instead of leaking it or waiting for DrainTimeout.
func TestDirectCloseStopsFollowOnRun(t *testing.T) {
	t.Parallel()
	g := newGates(refuse(), answer("follow"))
	r := newRig(t, nil, withModel(g.model()))
	s := r.create(t.TempDir())
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "p1"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	testkit.Eventually(t, "first call", func() bool { return g.count() == 1 })
	if status, sent := r.send(s.ID, contract.MessageFollowUp, "f1"); status != http.StatusAccepted || !sent.Queued {
		t.Fatalf("follow-up = %d %+v", status, sent)
	}
	g.open(0)
	testkit.Eventually(t, "follow-on blocked in model", func() bool { return g.count() == 2 })

	ctx, cancel := context.WithTimeout(context.Background(), testkit.HangLimit)
	defer cancel()
	if err := r.h.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if r.h.isAdmitted(s.ID) || r.h.Leases().Runs != 0 {
		t.Fatalf("after Close: admitted=%v leases=%+v, want none", r.h.isAdmitted(s.ID), r.h.Leases())
	}
}

// Watcher filters out high-volume deltas and reconciles orphaned running state
// if EventsSkipped ever occurs.
func TestEventsSkippedReconcilesStuckRunning(t *testing.T) {
	t.Parallel()
	if watchEvent(core.TextDelta{}) {
		t.Fatal("watchEvent accepted TextDelta")
	}
	if !watchEvent(core.RunEnded{}) {
		t.Fatal("watchEvent rejected RunEnded")
	}
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), nil)
	s := r.create("ws")
	r.h.ledger.mu.Lock()
	r.h.ledger.running[s.ID] = "dropped-run"
	r.h.ledger.ended[s.ID] = make(chan struct{})
	r.h.ledger.mu.Unlock()

	r.h.observe(core.EventsSkipped{Skipped: 42})
	if r.h.isRunning(s.ID) {
		t.Fatal("session stayed running after EventsSkipped reconciliation")
	}

	// EventsSkipped clears finished local-delete tokens while preserving active
	// in-flight DELETE suppression.
	r.h.localDeletes.begin("s-active")
	r.h.localDeletes.begin("s-done")
	r.h.localDeletes.finish("s-done")
	r.h.observe(core.EventsSkipped{Skipped: 1})
	if !r.h.deletionAlreadyHandledOrSuperseded("s-active", time.Now()) {
		t.Fatal("EventsSkipped dropped active in-flight local delete suppression")
	}
	r.h.localDeletes.finish("s-active")
	if r.h.deletionAlreadyHandledOrSuperseded("s-done", time.Now()) {
		t.Fatal("EventsSkipped retained completed local delete token")
	}
}
