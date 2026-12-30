package harness

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// A Run that starts under a pause and cannot be held fails. It does not call the
// model of a Session that is to be paused.
func TestARunThatCannotBePausedCallsNoModel(t *testing.T) {
	t.Parallel()
	p, records := newProbedRig(t)
	main := p.start("work main")
	p.pause(main)
	records.probe(func(session string) error {
		if session != main {
			return errors.New("the store is down")
		}
		return nil
	})
	near := p.helper(main, contract.SpawnModeNotify, "work near")
	testkit.Eventually(t, "the Run to fail", func() bool { return p.runsEnded(near, core.RunStatusFailed) == 1 && !p.h.isAdmitted(near) })
	if got := p.callsOf("near"); got != 0 {
		t.Errorf("%d model calls under a pause that could not be made", got)
	}
	if held, _ := p.h.pauses.holding(near); held {
		t.Error("the pause still holds the Session whose Run is over")
	}
	p.shows(main, contract.PausePausing)
}

// A Run whose parents cannot be read may be under a pause that is in force. It
// fails, and does not call the model as if it were not.
func TestARunThatMayBeUnderAPauseCallsNoModel(t *testing.T) {
	t.Parallel()
	p, records := newProbedRig(t)
	main := p.start("work main")
	idle := p.helper(main, contract.SpawnModeNotify, "hello")
	p.done(idle, 1)
	testkit.Eventually(t, "the report", func() bool { return p.session(main).Helpers == 0 })
	p.pause(main)
	records.read(downFor(main))
	dropFacts(p.h, main)
	if _, err := p.client.Send(t.Context(), idle, contract.Message{Text: "work woken"}); err != nil {
		t.Fatal(err)
	}
	testkit.Eventually(t, "the Run to fail", func() bool { return p.runsEnded(idle, core.RunStatusFailed) == 1 && !p.h.isAdmitted(idle) })
	if got := p.callsOf("woken"); got != 0 {
		t.Errorf("%d model calls of a Run that may be under a pause", got)
	}
}

// A Run joins no pause that was lifted meanwhile, nor one it did not live to
// see. Whatever else keeps it from joining is an error, which fails its Turn.
func TestJoiningAPauseFailsOnlyWhenTheRunGoesOn(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	main := p.start("work main")
	p.pause(main)
	line, run, name := []string{main}, p.runsOf(main)[0], personHold(main)
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	for _, c := range []struct {
		what, name string
		ctx        context.Context
		run        models.RunID
		want       error
	}{
		{"a pause that was lifted", agentHold(main), gone, run, nil},
		{"a Run that is over", name, t.Context(), "run-over", nil},
		{"a Run that is held already", name, t.Context(), run, nil},
		{"a Run that is stopped", name, gone, run, context.Canceled},
	} {
		if err := p.h.joinPause(c.ctx, c.name, line, c.run); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.what, err, c.want)
		}
	}
}

// A closed Runner pauses nothing and says that no Run goes. A Run that goes all
// the same fails, and does not call the model past the pause it is under.
func TestARunOfAClosedRunnerIsNotLetPastAPause(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	main := p.start("work main")
	name, run := personHold(main), p.runsOf(main)[0]
	if _, err := p.h.openHold(name, main, ""); err != nil {
		t.Fatal(err)
	}
	p.h.beginDrain()
	if err := p.h.runner.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := p.h.joinPause(t.Context(), name, []string{main}, run); !errors.Is(err, host.ErrDraining) {
		t.Errorf("joining the pause = %v, want %v", err, host.ErrDraining)
	}
}

// A helper that is woken here waits while another Daemon says that a person
// paused the Session it depends on, and goes on with the resume that any Daemon
// is asked for.
func TestAHelperJoinsAPauseOfAnotherDaemon(t *testing.T) {
	t.Parallel()
	p, peers := newDeskRig(t, pausedAlready)
	main := p.create(t.TempDir()).ID
	near := p.helper(main, contract.SpawnModeNotify, "hello")
	free := p.helper(main, contract.SpawnModeDetach, "hello")
	p.done(near, 1)
	p.done(free, 1)
	testkit.Eventually(t, "the Run of the report", func() bool { return p.runsEnded(main, core.RunStatusCompleted) == 1 && !p.h.isAdmitted(main) })
	peers[0].at(main)
	peers[0].pauses(main)
	p.h.look(t.Context())

	p.open("near")
	p.open("free")
	p.prompted(near, "work near")
	p.prompted(free, "work free")
	p.parks(near)
	p.done(free, 2)
	if got := p.callsOf("near"); got != 0 {
		t.Errorf("%d model calls under a pause of another Daemon", got)
	}
	if keys := p.heldBy(near); !slices.Equal(keys, []string{personHold(main)}) {
		t.Errorf("the helper is held by %q", keys)
	}
	if roots := p.h.pauses.personPaused(); len(roots) != 0 {
		t.Errorf("this Daemon says it paused %q, which run in the other", roots)
	}
	p.resume(main)
	p.done(near, 2)
	if got := peers[0].wasAsked(); !slices.Equal(got, []string{"resume"}) {
		t.Errorf("the other Daemon was asked to %q", got)
	}
}

// What the last look says of a pause may be over by now, and joining it then
// would leave the helper paused with nobody to resume it. So it is asked again,
// while a resume that comes here has to wait.
func TestJoiningAPauseOfAnotherDaemonAsksAgain(t *testing.T) {
	t.Parallel()
	p, peers := newDeskRig(t, pausedAlready)
	main := p.create(t.TempDir()).ID
	near := p.helper(main, contract.SpawnModeNotify, "work near")
	p.calling("near")
	name, run := personHold(main), p.runsOf(near)[0]
	peers[0].at(main)
	peers[0].pauses(main)
	p.h.look(t.Context())
	if got := p.h.peers.pausedOf([]string{main, near}); !slices.Equal(got, []string{main}) {
		t.Fatalf("paused in another Daemon by the last look: %q", got)
	}

	peers[0].pauses()
	var waits atomic.Bool
	peers[0].looked(func() {
		if p.h.pauses.changing.Users(name) > 0 {
			waits.Store(true)
		}
	})
	if err := p.h.joinDesk(t.Context(), main, near, run); err != nil {
		t.Fatal(err)
	}
	if keys := p.heldBy(near); len(keys) != 0 || p.h.pauses.begin(near, run) {
		t.Errorf("the helper is held by %q under a pause that was lifted", keys)
	}
	if !waits.Load() {
		t.Error("a resume that comes while the other Daemon is asked does not wait")
	}

	// A helper that is detached meanwhile joins nothing, and leaves nothing in force.
	peers[0].pauses(main)
	if err := p.h.pauses.beginDetach(near); err != nil {
		t.Fatal(err)
	}
	if err := p.h.joinDesk(t.Context(), main, near, run); err != nil {
		t.Fatal(err)
	}
	p.h.pauses.endDetach(near)
	if keys := p.heldBy(near); len(keys) != 0 || p.h.pauses.begin(near, run) {
		t.Errorf("the helper that is being detached is held by %q", keys)
	}
}

// A transient status failure on the peer that advertised a pause must not treat
// the stale cache as confirmation; once the peer recovers unpaused, joinDesk
// lets the helper proceed without holding it. Also confirms an agent pause is
// never announced in Status.Paused.
func TestJoiningAPauseOfAnotherDaemonFailsOnUncertainStatus(t *testing.T) {
	t.Parallel()
	p, peers := newDeskRig(t, pausedAlready)
	main := p.start("work main")
	near := p.helper(main, contract.SpawnModeNotify, "work near")
	p.calling("near")
	p.controls(main, near, contract.ControlPause)
	if roots := p.h.pauses.personPaused(); len(roots) != 0 {
		t.Errorf("an agent pause was announced in Status.Paused: %q", roots)
	}
	p.controls(main, near, contract.ControlResume)

	run := p.runsOf(near)[0]
	remote := p.create(t.TempDir()).ID
	peers[0].at(remote)
	peers[0].pauses(remote)
	// [CONCURRENCY] a look that the Daemon began by itself may have asked before that, and look would take its answer.
	p.h.lookFresh(t.Context())
	if got := p.h.peers.pausedOf([]string{remote}); !slices.Equal(got, []string{remote}) {
		t.Fatalf("paused in another Daemon by the last look: %q", got)
	}

	peers[0].fails(true)
	peers[0].pauses()
	if err := p.h.joinDesk(t.Context(), remote, near, run); err == nil {
		t.Fatal("joinDesk succeeded on a failed peer status lookup, want an error")
	}
	if keys := p.heldBy(near); len(keys) != 0 {
		t.Errorf("helper held by %q after uncertain peer status", keys)
	}

	peers[0].fails(false)
	if err := p.h.joinDesk(t.Context(), remote, near, run); err != nil {
		t.Fatalf("joinDesk after recovery: %v", err)
	}
	if keys := p.heldBy(near); len(keys) != 0 {
		t.Errorf("helper held by %q after the peer recovered", keys)
	}
	p.h.lookFresh(t.Context())
	if got := p.h.peers.pausedOf([]string{remote}); len(got) != 0 {
		t.Errorf("stale peer pause of %q remained after recovery", got)
	}
}

// A look that gets no answer goes by what was known as it began. It does not bring
// back a pause that the Daemon itself said meanwhile is over.
func TestALookThatFailsBringsBackNoPauseThatIsOver(t *testing.T) {
	t.Parallel()
	p, peers := newDeskRig(t, pausedAlready)
	main := p.create(t.TempDir()).ID
	near := p.helper(main, contract.SpawnModeNotify, "work near")
	p.calling("near")
	run := p.runsOf(near)[0]
	peers[0].at(main)
	peers[0].pauses(main)
	p.h.lookFresh(t.Context())

	ask, asking, answer := holdOnce("")
	t.Cleanup(answer)
	peers[0].fails(true)
	peers[0].looked(func() { _ = ask("") })
	looked := make(chan struct{})
	go func() { defer close(looked); p.h.look(t.Context()) }()
	testkit.Receive(t, "the look that fails", asking)
	peers[0].fails(false)
	peers[0].pauses()
	if err := p.h.joinDesk(t.Context(), main, near, run); err != nil {
		t.Fatal(err)
	}
	answer()
	testkit.Receive(t, "the end of the look", looked)
	if got := p.h.peers.pausedOf([]string{main}); len(got) != 0 {
		t.Errorf("the look brought back the pause of %q", got)
	}
	if run := p.h.runElsewhere(main); run.socket != peers[0].socket {
		t.Errorf("the Session runs in %q by the look, want the Daemon that gave no answer", run.socket)
	}
}
