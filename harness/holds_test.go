package harness

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// probedStore is a store in which the Runner's look at a Record before it
// pauses or resumes the Run, a Log past every Entry, first asks onProbe, the read
// of a whole Record asks onRead, and a write to it onWrite.
type probedStore struct {
	*store.MemoryStore

	onProbe, onRead, onWrite atomic.Pointer[func(session string) error]
}

func (s *probedStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, h record.Header) error {
	if asked := s.onWrite.Load(); asked != nil {
		if err := (*asked)(id); err != nil {
			return err
		}
	}
	return s.MemoryStore.Append(ctx, id, after, entries, h)
}

func (s *probedStore) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	asked := s.onRead.Load()
	if after == math.MaxInt64 {
		asked = s.onProbe.Load()
	}
	if asked != nil && (after == math.MaxInt64 || after == 0) {
		if err := (*asked)(id); err != nil {
			return nil, err
		}
	}
	return s.MemoryStore.Log(ctx, id, after, limit)
}

func (s *probedStore) Load(ctx context.Context, id string) (record.Loaded, error) {
	if asked := s.onRead.Load(); asked != nil {
		if err := (*asked)(id); err != nil {
			return record.Loaded{}, err
		}
	}
	return s.MemoryStore.Load(ctx, id)
}

func (s *probedStore) probe(ask func(session string) error) { s.onProbe.Store(&ask) }
func (s *probedStore) read(ask func(session string) error)  { s.onRead.Store(&ask) }
func (s *probedStore) write(ask func(session string) error) { s.onWrite.Store(&ask) }

// downFor fails for one Session, as a store that is out of reach does.
func downFor(session string) func(string) error {
	return func(id string) error {
		if id == session {
			return errors.New("the store is down")
		}
		return nil
	}
}

func newProbedRig(t *testing.T) (*pauseRig, *probedStore) {
	t.Helper()
	s := &probedStore{MemoryStore: store.NewMemoryStore()}
	return newPauseRig(t, func(c *testConfig) { c.DataDir, c.Store.Records = "", s }), s
}

// family starts the task "work main" with two helpers at work under it, and
// returns the three Sessions.
func (p *pauseRig) family() []string {
	p.t.Helper()
	main := p.start("work main")
	ids := []string{main}
	for _, name := range []string{"near", "apart"} {
		ids = append(ids, p.helper(main, contract.SpawnModeNotify, "work "+name))
		p.calling(name)
	}
	return ids
}

// finishes lets the Sessions of family go on, and fails the test unless each
// completes with no Run canceled.
func (p *pauseRig) finishes(ids []string) {
	p.t.Helper()
	for _, name := range []string{"main", "near", "apart"} {
		p.open(name)
	}
	for _, id := range ids {
		testkit.Eventually(p.t, "the completed Run", func() bool { return p.runsEnded(id, core.RunStatusCompleted) > 0 && !p.h.isAdmitted(id) })
		if got := p.runsEnded(id, core.RunStatusCanceled) + p.runsEnded(id, core.RunStatusFailed); got != 0 {
			p.t.Errorf("%d Runs of %s did not complete", got, id)
		}
	}
}

// heldBy lists the keys that the Runner holds the Run of a Session under.
func (p *pauseRig) heldBy(id string) []string {
	p.t.Helper()
	state, err := p.h.runner.PauseState(p.t.Context(), id)
	if err != nil {
		p.t.Fatalf("pause state of %s: %v", id, err)
	}
	return state.Keys
}

// A pause that fails on one Run lets go of those it held by then, also when the
// caller is gone, so no Session is left paused that nobody was told of.
func TestAPauseThatFailsHoldsNothing(t *testing.T) {
	t.Parallel()
	down := errors.New("the store is down")
	for name, c := range map[string]struct {
		fail func(leave context.CancelFunc) error
		want error
	}{
		"the store fails":    {func(context.CancelFunc) error { return down }, down},
		"the caller is gone": {func(leave context.CancelFunc) error { leave(); return nil }, context.Canceled},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p, records := newProbedRig(t)
			ids := p.family()
			ctx, leave := context.WithCancel(t.Context())
			defer leave()
			// The second Run cannot be paused, whichever it is.
			var probes atomic.Int32
			records.probe(func(string) error {
				if probes.Add(1) == 2 {
					return c.fail(leave)
				}
				return nil
			})
			if _, err := p.h.pause(ctx, personHold(ids[0]), ids[0], ""); !errors.Is(err, c.want) {
				t.Fatalf("pause = %v, want %v", err, c.want)
			}
			if got := probes.Load(); got != 3 {
				t.Errorf("the Runner was asked %d times, want for two pauses and the resume of the first", got)
			}
			if names := p.h.pauses.over(ids); len(names) != 0 {
				t.Errorf("the pauses %q are in force", names)
			}
			for _, id := range ids {
				p.shows(id, "")
				if keys := p.heldBy(id); len(keys) != 0 {
					t.Errorf("the Run of %s is held by %q", id, keys)
				}
			}
			p.finishes(ids)
		})
	}
}

// With the store gone for good a failed pause cannot let go of what it held. It
// then stays in force and shown, and a resume lifts it once the store is back.
func TestAFailedPauseThatStaysCanBeResumed(t *testing.T) {
	t.Parallel()
	p, records := newProbedRig(t)
	ids := p.family()
	var probes atomic.Int32
	records.probe(func(string) error {
		if probes.Add(1) > 1 {
			return errors.New("the store is down")
		}
		return nil
	})
	if _, err := p.h.pause(t.Context(), personHold(ids[0]), ids[0], ""); err == nil || models.NotRun(err) {
		t.Fatalf("pause = %v, want an error that does not say nothing was done", err)
	}
	records.probe(func(string) error { return nil })
	if names := p.h.pauses.over(ids); !slices.Equal(names, []string{personHold(ids[0])}) {
		t.Errorf("the pauses in force are %q", names)
	}
	p.resume(ids[0])
	for _, id := range ids {
		p.shows(id, "")
	}
	p.finishes(ids)
}

// A second pause that comes while a Run waits which followed a paused one
// holds that Run at once, and not only from its next Turn on: it stays paused
// as the first is lifted.
func TestARunThatFollowsIsHeldByASecondPause(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	main := p.start("work main")
	near := p.helper(main, contract.SpawnModeNotify, "break near")
	p.calling("near")
	if _, err := p.client.Send(t.Context(), near, contract.Message{Kind: contract.MessageSteer, Text: "work next"}); err != nil {
		t.Fatal(err)
	}
	p.pause(near)
	p.open("near")
	testkit.Eventually(t, "the next Run", func() bool {
		runs := p.runsOf(near)
		return len(runs) == 2 && p.h.sessions.runOf(near) == runs[1]
	})
	p.parks(near)
	p.open("next")

	p.controls(main, near, contract.ControlPause)
	if got, want := p.heldBy(near), []string{agentHold(near), personHold(near)}; !slices.Equal(got, want) {
		t.Errorf("the following Run is held by %q, want %q", got, want)
	}
	p.resume(near)
	p.shows(near, contract.PausePaused)
	if got := p.heldBy(near); !slices.Equal(got, []string{agentHold(near)}) || p.callsOf("next") != 0 {
		t.Errorf("held by %q after %d model calls, want the Agent's pause alone and none", got, p.callsOf("next"))
	}
	if text := p.controls(main, near, contract.ControlResume); !strings.Contains(text, "goes on") {
		t.Errorf("resume = %q", text)
	}
	p.done(near, 1)
	if runs, calls := len(p.runsOf(near)), p.callsOf("next"); runs != 2 || calls != 1 {
		t.Errorf("%d Runs and %d model calls of the second, want 2 and 1", runs, calls)
	}
}

// The Run a pause is made on is the last to start. An Event read late, of a Run
// that ended or of a Session gone idle, changes nothing.
func TestALateRunEventKeepsTheRunToPause(t *testing.T) {
	t.Parallel()
	h := newPauseRig(t).h
	if err := h.reserve("s"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.sessions.wg.Done)
	for _, step := range []struct {
		what string
		do   func()
		want models.RunID
	}{
		{"the first Run starts", func() { h.runStarted("s", "r1") }, "r1"},
		{"it ends", func() { h.runEnded("s", "r1") }, "r1"},
		{"the second starts", func() { h.runStarted("s", "r2") }, "r2"},
		{"the fourth comes to a model call", func() { h.runEnded("s", "r2"); h.pauses.begin("s", "r4") }, "r4"},
		{"the start of the third is read", func() { h.runStarted("s", "r3") }, "r4"},
		{"the start of the fourth is read", func() { h.runEnded("s", "r3"); h.runStarted("s", "r4") }, "r4"},
		{"the fifth starts", func() { h.runEnded("s", "r4"); h.runStarted("s", "r5") }, "r5"},
		{"the Session goes idle", func() { h.runEnded("s", "r5"); h.clearAdmission("s") }, ""},
		{"the start of a sixth is read after it", func() { h.runStarted("s", "r6") }, ""},
	} {
		step.do()
		h.pauses.mu.Lock()
		got := h.pauses.begun["s"]
		h.pauses.mu.Unlock()
		if got != step.want {
			t.Fatalf("after %s: a pause is made on %q, want %q", step.what, got, step.want)
		}
	}
}

// A pause that is asked for again and fails leaves the one there was.
func TestAPauseThatFailsAgainKeepsTheFirst(t *testing.T) {
	t.Parallel()
	p, records := newProbedRig(t)
	ids := p.family()
	name := personHold(ids[0])
	p.pause(ids[0])
	records.probe(downFor(ids[1]))
	if made, err := p.h.pause(t.Context(), name, ids[0], ""); err == nil || made != (pauseMade{}) || models.NotRun(err) {
		t.Fatalf("the second pause = %+v, %v, want an error of one that is not new", made, err)
	}
	records.probe(downFor(""))
	for _, id := range ids {
		if keys := p.heldBy(id); !slices.Equal(keys, []string{name}) {
			t.Errorf("the Run of %s is held by %q after the second pause failed", id, keys)
		}
	}
	p.resume(ids[0])
	p.finishes(ids)
}
