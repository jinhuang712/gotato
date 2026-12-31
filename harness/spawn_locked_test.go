package harness

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// says plays a send call of from to the Session to.
func (d *detachRig) says(from, to string) models.ToolResult {
	d.t.Helper()
	res, err := d.h.runSend(d.t.Context(), models.ToolUse{SessionID: models.SessionID(from), Arguments: sendCallJSON(d.t, contract.SendArgs{To: to, Message: "look at the prices too"})}, nil)
	if err != nil {
		d.t.Fatal(err)
	}
	return res
}

// writes has a person write to a Session by both routes that take a message, and
// returns the codes of the refusals.
func (d *detachRig) writes(id string) (codes []string) {
	d.t.Helper()
	for _, route := range []string{contract.RoutePrompt, contract.RouteMessages} {
		var answer struct {
			Code   string `json:"code"`
			NotRun bool   `json:"not_run"`
		}
		status := d.do(http.MethodPost, path(route, id), contract.Prompt{Text: "how should it round?"}, &answer)
		if status/100 != 2 && !answer.NotRun {
			d.t.Errorf("%s = %d %+v, want a refusal that says nothing ran", route, status, answer)
		}
		codes = append(codes, answer.Code)
	}
	return codes
}

// A locked helper takes no message, of a person or of an Agent, while it works and
// once it is done. A person can still pause and stop it.
func TestALockedHelperTakesNoMessages(t *testing.T) {
	t.Parallel()
	d := newDetachRig(t, nil)
	parent := d.create(t.TempDir()).ID
	child := d.spawn(parent, contract.SpawnArgs{Prompt: "find the bug\nhold", Mode: contract.SpawnModeNotify, Locked: true})
	refused := func(when string) {
		t.Helper()
		if codes := d.writes(child); codes[0] != string(models.CodeInvalidState) || codes[1] != codes[0] {
			t.Errorf("%s, a person's messages were answered with %q", when, codes)
		}
		if res := d.says(parent, child); res.Status != models.ToolResultStatusFailed || !strings.Contains(res.SafeError, "locked") {
			t.Errorf("%s, the message of its caller = %+v", when, res)
		}
	}
	if all := d.helpersOf(parent); len(all) != 1 || !all[0].Locked {
		t.Errorf("the list says %+v, want a locked helper", all)
	}
	refused("at work")
	for _, route := range []string{contract.RoutePause, contract.RouteResume} {
		if status := d.do(http.MethodPost, path(route, child), nil, nil); status != http.StatusNoContent {
			t.Errorf("%s = %d", route, status)
		}
	}
	d.release()
	d.ended(child)
	refused("done")

	stopped := d.spawn(parent, contract.SpawnArgs{Prompt: "find another\nhold\ncling", Mode: contract.SpawnModeNotify, Locked: true})
	<-d.clings
	if status := d.do(http.MethodPost, path(contract.RuntimeRouteAbort, stopped), nil, nil); status != http.StatusAccepted {
		t.Errorf("stop = %d", status)
	}
	testkit.Eventually(t, "it to stop", func() bool { return d.runsEnded(stopped, core.RunStatusCanceled) == 1 })
}

// The helpers that a locked Session started still reach it.
func TestALockedHelperHearsItsOwnHelpers(t *testing.T) {
	t.Parallel()
	d := newDetachRig(t, nil)
	parent := d.create(t.TempDir()).ID
	child := d.spawn(parent, contract.SpawnArgs{Prompt: "quick", Mode: contract.SpawnModeNotify, Locked: true})
	own := d.spawn(parent, contract.SpawnArgs{Prompt: "quick", Mode: contract.SpawnModeNotify})
	d.h.keep(own, map[string]string{contract.SessionParent: child})
	if res := d.says(own, child); res.Status != models.ToolResultStatusOK {
		t.Errorf("the message of its own helper = %+v", res)
	}
}

// A lock keeps the reply of a helper. A Session that is independent has none, so
// spawn refuses to lock one, and a helper that is detached takes messages again.
func TestOnlyAHelperIsLocked(t *testing.T) {
	t.Parallel()
	d := newDetachRig(t, nil)
	if _, refusal := d.h.validateSpawn(contract.SpawnArgs{Prompt: "quick", Mode: contract.SpawnModeDetach, Locked: true}); !strings.Contains(refusal, "locked") {
		t.Errorf("a locked independent Session is refused with %q", refusal)
	}
	parent := d.create(t.TempDir()).ID
	child := d.spawn(parent, contract.SpawnArgs{Prompt: "quick", Mode: contract.SpawnModeNotify, Locked: true})
	d.ended(child)
	testkit.Eventually(t, "both to rest", func() bool { return !d.h.isAdmitted(parent) && !d.h.isAdmitted(child) })
	d.detach(parent, child)
	d.completes(child, contract.Prompt{Text: "a person"}, 2)
}

// Each helper that a schedule starts is locked as its spawn said.
func TestAScheduleKeepsTheLockOfItsSpawn(t *testing.T) {
	t.Parallel()
	d := newDetachRig(t, nil)
	clock := &fakeClock{cur: time.Date(2026, 6, 15, 8, 50, 0, 0, time.UTC)}
	d.h.setClock(clock.now)
	parent := d.create(t.TempDir()).ID
	d.spawn(parent, contract.SpawnArgs{Prompt: "Read the front page", After: "10m", Locked: true})
	clock.set(clock.now().Add(11 * time.Minute))
	d.h.sched.poke()
	testkit.Eventually(t, "the scheduled helper", func() bool { return len(d.helpersOf(parent)) == 1 })
	if !d.helpersOf(parent)[0].Locked {
		t.Error("the helper of the schedule is open")
	}
}
