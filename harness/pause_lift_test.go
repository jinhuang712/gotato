package harness

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// A resume that fails on one Run leaves the pause in force, so that asking again
// reaches those that are left.
func TestAPauseThatIsLiftedInPartCanBeLiftedAgain(t *testing.T) {
	t.Parallel()
	p, records := newProbedRig(t)
	ids := p.family()
	name := personHold(ids[0])
	p.pause(ids[0])
	records.probe(downFor(ids[1]))
	lifted, err := p.h.lift(t.Context(), name)
	records.probe(downFor(""))
	if err == nil || !lifted || !slices.Contains(p.h.pauses.over(ids), name) {
		t.Fatalf("lift = %v, %v with the pauses %q in force, want it to fail and to stay", lifted, err, p.h.pauses.over(ids))
	}
	if keys := p.heldBy(ids[1]); !slices.Equal(keys, []string{name}) {
		t.Errorf("the Run that was not reached is held by %q", keys)
	}
	if some := len(p.heldBy(ids[0])) == 0 || len(p.heldBy(ids[2])) == 0; models.NotRun(err) == some {
		t.Errorf("the error says nothing was done: %v, with some Runs let go: %v", models.NotRun(err), some)
	}
	p.resume(ids[0])
	for _, id := range ids {
		if keys := p.heldBy(id); len(keys) != 0 {
			t.Errorf("the Run of %s is still held by %q", id, keys)
		}
	}
	p.finishes(ids)
}

// A resume reaches the Run that is held, also when what is known here is the ID
// of one before it.
func TestAPauseOfARunKnownByAnOldIDIsLifted(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	main := p.start("work main")
	p.pause(main)
	p.h.pauses.mu.Lock()
	p.h.pauses.begun[main] = "run-old"
	p.h.pauses.mu.Unlock()
	p.resume(main)
	if keys := p.heldBy(main); len(keys) != 0 {
		t.Errorf("the Run is still held by %q", keys)
	}
}

// A pause that is asked for while the one before it is about to be lifted, since
// its Session went idle, is a pause of its own: the lift leaves it alone. When it
// fails it leaves nothing of either.
func TestLeavePausesKeepsAPauseThatCameSince(t *testing.T) {
	t.Parallel()
	for name, fails := range map[string]bool{"the new pause holds": false, "the new pause fails": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newPauseRig(t)
			main := p.start("answer main")
			near := p.helper(main, contract.SpawnModeNotify, "work near")
			p.calling("near")
			p.pause(main)
			name, changing := personHold(main), &p.h.pauses.changing
			unlock := changing.Lock(name)
			p.open("main")
			testkit.Eventually(t, "the lift to wait its turn", func() bool { return changing.Users(name) == 2 })
			ctx, leave := context.WithCancel(t.Context())
			defer leave()
			if fails {
				leave()
			}
			made, err := p.h.pauseLocked(ctx, name, main, "")
			unlock()
			if fails != errors.Is(err, context.Canceled) || made.isNew == fails || !made.renewed() {
				t.Fatalf("the new pause = %+v, %v", made, err)
			}
			testkit.Eventually(t, "the lift to be over", func() bool { return changing.Users(name) == 0 })
			if fails {
				if keys := p.heldBy(near); len(keys) != 0 {
					t.Errorf("the helper is held by %q", keys)
				}
				p.open("near")
				p.done(near, 1)
				return
			}
			p.open("near")
			p.parks(near)
			if keys := p.heldBy(near); !slices.Equal(keys, []string{name}) {
				t.Errorf("the helper is held by %q, want the new pause", keys)
			}
			p.resume(main)
			p.done(near, 1)
		})
	}
}

// The pause of an Agent whose work ended is lifted once the store that failed
// then is back, without anybody asking: nobody is left who would.
func TestLeavePausesTriesAgainWhenTheStoreFails(t *testing.T) {
	t.Parallel()
	p, records := newProbedRig(t)
	main := p.start("answer main")
	near := p.helper(main, contract.SpawnModeNotify, "work near")
	p.calling("near")
	p.controls(main, near, contract.ControlPause)
	p.open("near")
	p.parks(near)
	var failed atomic.Int32
	records.probe(func(id string) error {
		if id == near {
			failed.Add(1)
			return errors.New("the store is down")
		}
		return nil
	})
	p.open("main")
	name := agentHold(near)
	// The end of the Agent's work tries once, and the retry goes on trying.
	testkit.Eventually(t, "the lift to be tried again", func() bool { return failed.Load() >= 3 })
	if !p.h.pauses.isClosing(name) || p.act.Calls() != 0 {
		t.Error("the helper went on while the store was down")
	}
	if p.h.pauses.beginRetry(name) {
		t.Error("another retry of the same pause could start")
	}
	records.probe(downFor(""))
	p.done(near, 1)
	testkit.Eventually(t, "the retry to end", func() bool {
		p.h.pauses.mu.Lock()
		defer p.h.pauses.mu.Unlock()
		return len(p.h.pauses.retrying) == 0 && len(p.h.pauses.holds) == 0
	})
	if runs := p.runsOf(near); len(runs) != 1 {
		t.Errorf("the helper took %d Runs, want the paused one", len(runs))
	}
}

// A pause that is in force anew is not lifted by the retry for the one before it,
// and a Daemon that closes does not wait for a store that stays away.
func TestLeavePausesTriesAgainOnlyWhileThePauseIsOver(t *testing.T) {
	t.Parallel()
	p, records := newProbedRig(t)
	main := p.start("answer main")
	near := p.helper(main, contract.SpawnModeNotify, "work near")
	p.calling("near")
	p.pause(main)
	p.open("near")
	p.parks(near)
	records.probe(downFor(near))
	p.open("main")
	name := personHold(main)
	retries := func() bool {
		p.h.pauses.mu.Lock()
		defer p.h.pauses.mu.Unlock()
		return p.h.pauses.retrying[name]
	}
	testkit.Eventually(t, "the retry", retries)
	unlock := p.h.pauses.changing.Lock(name)
	records.probe(downFor(""))
	made, err := p.h.pauseLocked(t.Context(), name, main, "")
	unlock()
	if err != nil || !made.isNew || !made.renewed() {
		t.Fatalf("the new pause = %+v, %v", made, err)
	}
	testkit.Eventually(t, "the retry to end", func() bool { return !retries() })
	if keys := p.heldBy(near); !slices.Equal(keys, []string{name}) {
		t.Errorf("the helper is held by %q, want the new pause", keys)
	}
	records.probe(downFor(near))
	p.h.pauses.reclose(name, pauseMade{was: holdOver})
	p.h.liftClosing(name)
	if !retries() {
		t.Error("the pause that is over again is not tried again")
	}
	// The rig fails the test when Close does not end in time.
}

// A pause of an Agent that fails while the one before it is still to be lifted
// leaves that one as it was: the Agent's, so the end of its work ends it.
func TestAFailedPauseLeavesTheAgentsPauseToItsOwner(t *testing.T) {
	t.Parallel()
	p, records := newProbedRig(t)
	main := p.start("answer main")
	near := p.helper(main, contract.SpawnModeNotify, "work near")
	p.calling("near")
	p.controls(main, near, contract.ControlPause)
	p.open("near")
	p.parks(near)
	records.probe(downFor(near))
	p.open("main")
	name := agentHold(near)
	testkit.Eventually(t, "the pause to be over", func() bool { return p.h.pauses.isClosing(name) && !p.h.isAdmitted(main) })
	if err := p.h.reserve(main); err != nil {
		t.Fatal(err)
	}
	defer p.h.unreserve(main)
	unlock := p.h.pauses.changing.Lock(name)
	defer unlock()
	records.probe(downFor(""))
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.h.pauseLocked(canceled, name, near, main); !errors.Is(err, context.Canceled) {
		t.Fatalf("the pause = %v, want it canceled", err)
	}
	if !p.h.pauses.isClosing(name) {
		t.Fatal("the pause before it is no longer to be lifted")
	}
	if held, _ := p.h.pauses.holding(near); held {
		t.Error("the pause still holds the helper it let go")
	}
	if _, err := p.h.openHold(name, near, main); err != nil {
		t.Fatal(err)
	}
	if _, byPerson := p.h.pauses.holding(near); byPerson {
		t.Error("the pause of the Agent counts as one of the person")
	}
}
