package harness

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// users is how many hold or wait for the lock of key.
func (l *keyedLocker) users(key string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if entry := l.locks[key]; entry != nil {
		return entry.refs
	}
	return 0
}

// A Session is free for its next Run only once the pauses of the last are over,
// so the end of one Run never forgets the pause of the next.
func TestReAdmittedSessionKeepsItsOwnPause(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*Harness){
		"the Run settled":     func(h *Harness) { h.clearAdmission("s"); h.sessions.wg.Done() },
		"no Run was launched": func(h *Harness) { h.unreserve("s") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newPauseRig(t).h
			if err := h.reserve("s"); err != nil {
				t.Fatal(err)
			}
			h.pauses.noteStarted("s", "", "r1", h.isAdmitted)
			h.pauses.mu.Lock()
			ended := make(chan struct{})
			go func() { defer close(ended); end(h) }()
			for range 20 {
				if !h.isAdmitted("s") {
					t.Error("the Session is free while its pauses are still to end")
					break
				}
				time.Sleep(pollEvery)
			}
			h.pauses.mu.Unlock()
			<-ended

			if err := h.reserve("s"); err != nil {
				t.Fatal(err)
			}
			defer h.unreserve("s")
			h.pauses.noteStarted("s", "r1", "r2", h.isAdmitted)
			if _, err := h.openHold(personHold("s"), "s", ""); err != nil {
				t.Fatal(err)
			}
			if runs, held := h.pauses.runsOf(personHold("s")); !held || runs["s"] != "r2" {
				t.Errorf("the pause of the next Run holds %v", runs)
			}
		})
	}
}

// An Agent whose work ended pauses nothing more: nobody would be left to resume
// it.
func TestAnAgentAtRestMakesNoPause(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	main := p.create(t.TempDir()).ID
	near := p.helper(main, contract.SpawnModeNotify, "work near")
	p.calling("near")
	if made, err := p.h.pause(t.Context(), agentHold(near), near, main); made.isNew || !errors.Is(err, host.ErrNoRun) {
		t.Errorf("pause = %+v, %v, want %v", made, err, host.ErrNoRun)
	}
	if res, text := p.control(main, near, contract.ControlPause); res.Status != models.ToolResultStatusFailed {
		t.Errorf("control = %q", text)
	}
	if p.h.pauses.isClosing(agentHold(near)) || len(p.h.pauses.over([]string{near})) != 0 || len(p.heldBy(near)) != 0 {
		t.Error("the refused pause left something in force")
	}
	p.open("near")
	p.done(near, 1)
}

// A pause and a detach of one helper take turns, so no helper is left paused by a
// parent it no longer has.
func TestAPauseAndADetachTakeTurns(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ first, second, why, mode string }{
		{contract.ControlDetach, contract.ControlPause, "is not a wait or notify helper of", contract.SpawnModeDetach},
		{contract.ControlPause, contract.ControlDetach, "is paused", contract.SpawnModeNotify},
	} {
		t.Run(c.first+" first", func(t *testing.T) {
			t.Parallel()
			p, records := newProbedRig(t)
			main := p.start("work main")
			near := p.helper(main, contract.SpawnModeNotify, "work near")
			p.calling("near")
			reading, goOn := make(chan struct{}), make(chan struct{})
			stall := sync.OnceFunc(func() { close(reading); <-goOn })
			records.read(func(id string) error {
				if id == near {
					stall()
				}
				return nil
			})
			answers := map[string]chan error{c.first: make(chan error, 1), c.second: make(chan error, 1)}
			play := func(action string) {
				_, err := p.h.control(t.Context(), main, near, action)
				answers[action] <- err
			}
			go play(c.first)
			<-reading
			go play(c.second)
			testkit.Eventually(t, "the second to wait its turn", func() bool { return p.h.reports.turns.users(near) == 2 })
			close(goOn)
			if err := <-answers[c.first]; err != nil {
				t.Errorf("%s = %v", c.first, err)
			}
			if err := <-answers[c.second]; err == nil || !strings.Contains(err.Error(), c.why) {
				t.Errorf("%s = %v, want a refusal with %q", c.second, err, c.why)
			}
			held, _ := p.h.pauses.holding(near)
			info, err := p.client.Session(t.Context(), near)
			if err != nil || info.SpawnMode != c.mode || held != (c.mode == contract.SpawnModeNotify) {
				t.Errorf("the helper is in mode %q and held %v, %v", info.SpawnMode, held, err)
			}
		})
	}
}

// detachRace is a detach of the helper near of main, both at work, that waits
// where newDetachRace says until goOn.
type detachRace struct {
	*pauseRig

	main, near string
	goOn       func()
	detached   chan error
}

// detachPoint is where a detach waits: before it reads the helper's Events, which
// is after it looked for a pause, or as it stores the mode.
type detachPoint int

const (
	detachReading detachPoint = iota
	detachStoring
)

// newDetachRace begins the detach and returns once it waits at point, where it
// then fails with fail.
func newDetachRace(t *testing.T, point detachPoint, fail error) *detachRace {
	t.Helper()
	p, records := newProbedRig(t)
	hold := make(chan struct{})
	r := &detachRace{pauseRig: p, main: p.start("work main"), goOn: sync.OnceFunc(func() { close(hold) }), detached: make(chan error, 1)}
	t.Cleanup(r.goOn)
	r.near = p.helper(r.main, contract.SpawnModeNotify, "work near")
	p.calling("near")
	waits, asked := make(chan struct{}), 0
	var mu sync.Mutex
	stall := func(at int) func(string) error {
		return func(id string) error {
			mu.Lock()
			defer mu.Unlock()
			if id != r.near {
				return nil
			}
			asked++
			if asked != at {
				return nil
			}
			close(waits)
			<-hold
			return fail
		}
	}
	switch point {
	case detachReading:
		records.read(stall(2))
	case detachStoring:
		records.write(stall(1))
	}
	go func() { r.detached <- p.h.detachHelper(t.Context(), r.main, r.near) }()
	<-waits
	return r
}

// A person can pause the parent at any moment of a detach. The helper is then
// either paused and stays a helper, or independent and not paused.
func TestAPauseOfTheParentAndADetachTakeTurns(t *testing.T) {
	t.Parallel()
	t.Run("the pause comes first", func(t *testing.T) {
		t.Parallel()
		r := newDetachRace(t, detachReading, nil)
		r.pause(r.main)
		r.goOn()
		if err := <-r.detached; !errors.Is(err, errPausedByUser) {
			t.Errorf("detach = %v, want %v", err, errPausedByUser)
		}
		if mode := r.metadata(r.near)[contract.SessionSpawnMode]; mode != contract.SpawnModeNotify {
			t.Errorf("the refused detach changed the mode to %q", mode)
		}
		r.open("near")
		r.parks(r.near)
		r.resume(r.main)
		r.done(r.near, 1)
	})
	t.Run("the detach comes first", func(t *testing.T) {
		t.Parallel()
		r := newDetachRace(t, detachStoring, nil)
		r.pause(r.main)
		if keys := r.heldBy(r.near); len(keys) != 0 {
			t.Errorf("the helper that is being detached is held by %q", keys)
		}
		r.goOn()
		if err := <-r.detached; err != nil {
			t.Errorf("detach = %v", err)
		}
		// Whoever listed the helpers before the detach comes too late with this one.
		r.h.addHeld(personHold(r.main), r.near)
		if held, _ := r.h.pauses.holding(r.near); held {
			t.Error("the detached Session is under the pause of its parent")
		}
		r.open("near")
		r.done(r.near, 1)
		r.shows(r.main, contract.PausePausing)
	})
	t.Run("the detach fails", func(t *testing.T) {
		t.Parallel()
		r := newDetachRace(t, detachStoring, errors.New("the store is down"))
		r.pause(r.main)
		r.goOn()
		if err := <-r.detached; err == nil {
			t.Fatal("the detach did not fail")
		}
		// The failed write ends its Run. It is still a helper, whose next Run joins the pause.
		r.open("near")
		testkit.Eventually(t, "the Run to end", func() bool { return !r.h.isAdmitted(r.near) })
		r.open("again")
		r.prompted(r.near, "work again")
		r.parks(r.near)
		if got := r.callsOf("again"); got != 0 {
			t.Errorf("%d model calls under the pause", got)
		}
		r.resume(r.main)
		r.done(r.near, 1)
	})
	t.Run("the helper itself is paused", func(t *testing.T) {
		t.Parallel()
		r := newDetachRace(t, detachStoring, nil)
		r.pause(r.near)
		r.goOn()
		if err := <-r.detached; err != nil {
			t.Errorf("detach = %v", err)
		}
		if keys := r.heldBy(r.near); !slices.Equal(keys, []string{personHold(r.near)}) {
			t.Errorf("the helper is held by %q, want by the pause of its own", keys)
		}
	})
}
