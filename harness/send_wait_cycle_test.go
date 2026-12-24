package harness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// Sessions that wait for each other would all time out, so the send that
// closes the circle is refused at once, and costs its target no activity.
func TestSendWaitRefusesACycle(t *testing.T) {
	t.Parallel()
	g := newSendGroup(t, 3)
	a, b, c := g.ids[0], g.ids[1], g.ids[2]
	fromA, aDone := g.ask(t.Context(), a, b, "a asks b")
	fromB, bDone := g.ask(t.Context(), b, c, "b asks c")
	waitForA := contract.SendArgs{To: a, Message: "and you?", Mode: contract.SendModeWait}
	g.refused("the Session a waits for", b, waitForA, "waiting for you")
	g.refused("the Session behind it", c, waitForA, "waiting for you")
	g.ranNothing(a)
	if active := g.h.sessions.activeAlone(); slices.Contains(active, a) {
		t.Errorf("the refused sends cost their target activity: %v did something without a person", active)
	}

	g.send(t.Context(), c, contract.SendArgs{To: b, ReplyTo: fromB.ReplyTo, Message: "c answers"})
	g.send(t.Context(), b, contract.SendArgs{To: a, ReplyTo: fromA.ReplyTo, Message: "b answers"})
	if got := g.result(aDone).text + ", " + g.result(bDone).text; got != "b answers, c answers" {
		t.Errorf("replies = %q", got)
	}
	// Nobody waits any more, so the same send goes through.
	asked, done := g.ask(t.Context(), c, a, "and you?")
	g.send(t.Context(), a, contract.SendArgs{To: c, ReplyTo: asked.ReplyTo, Message: "a answers"})
	if res := g.result(done); res.text != "a answers" {
		t.Errorf("send after the circle opened = %s %q", res.Status, res.text)
	}
}

// A caller held by its spawn call reads no message before the child ends, so a
// child that waits for it is told at once and not after the timeout.
func TestSendWaitFromAChildItsCallerWaitsFor(t *testing.T) {
	t.Parallel()
	var callerID atomic.Value
	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		user, answered := testkit.UserText(req), lastIsToolResult(req)
		switch {
		case strings.Contains(user, "start-child") && !answered:
			return testkit.ToolCalls(spawnOf(t, "sp", contract.SpawnArgs{Prompt: "child-task"})), nil
		case strings.Contains(user, "child-task") && !answered:
			args := contract.SendArgs{To: callerID.Load().(string), Message: "which one?", Mode: contract.SendModeWait}
			return testkit.ToolCalls(models.ToolCall{ID: "ask", ToolID: contract.ToolSend, Arguments: sendCallJSON(t, args)}), nil
		default:
			return testkit.Text("done"), nil
		}
	}, nil)
	caller := r.create(t.TempDir())
	callerID.Store(caller.ID)
	if status, code := r.prompt(caller.ID, contract.Prompt{Text: "start-child"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "the caller completes", func() bool { return r.runsEnded(caller.ID, core.RunStatusCompleted) == 1 })
	r.wantSpawnReport(caller.ID, "sp", "done")
	spawned, _ := r.findToolResult(caller.ID, "sp")
	asked, text := r.findToolResult(spawned.Metadata[contract.MetaSessionID], "ask")
	if asked == nil || asked.Status != models.ToolResultStatusFailed || !strings.Contains(text, "waiting for you") {
		t.Errorf("ask = %+v %q, want it refused", asked, text)
	}
}

// A spawn call that waits closes a circle as a send does, through any Session
// on the way, for as long as the call lasts and however it ends.
func TestSendWaitRefusesACycleThroughASpawn(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		end  func(g *sendGroup, cancel context.CancelFunc)
		want models.ToolResultStatus
	}{
		{"until the child completes", func(g *sendGroup, _ context.CancelFunc) { g.release() }, models.ToolResultStatusOK},
		{"until the call is canceled", func(_ *sendGroup, cancel context.CancelFunc) { cancel() }, models.ToolResultStatusCanceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := newSendGroup(t, 2)
			defer g.release()
			caller, peer := g.ids[0], g.ids[1]
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			child, spawned := g.spawn(ctx, caller)

			// caller spawned child, which asks peer: neither may wait for caller.
			fromChild, answered := g.ask(t.Context(), child, peer, "child asks peer")
			waitForCaller := contract.SendArgs{To: caller, Message: "and you?", Mode: contract.SendModeWait}
			g.refused("the child", child, waitForCaller, "waiting for you")
			g.refused("the peer the child asks", peer, waitForCaller, "waiting for you")
			g.ranNothing(caller)
			g.send(t.Context(), peer, contract.SendArgs{To: child, ReplyTo: fromChild.ReplyTo, Message: "peer answers"})
			if res := g.result(answered); res.text != "peer answers" {
				t.Errorf("the child read %s %q", res.Status, res.text)
			}

			tc.end(g, cancel)
			select {
			case res := <-spawned:
				if res.Status != tc.want {
					t.Errorf("spawn = %s %q, want %s", res.Status, res.SafeError, tc.want)
				}
			case <-time.After(testkit.HangLimit):
				t.Fatal("the spawn never returned")
			}
			// The caller is free again, so its child may ask it.
			asked, done := g.ask(t.Context(), child, caller, "and you?")
			g.send(t.Context(), caller, contract.SendArgs{To: child, ReplyTo: asked.ReplyTo, Message: "caller answers"})
			if res := g.result(done); res.text != "caller answers" {
				t.Errorf("the child read %s %q after the spawn", res.Status, res.text)
			}
			if open := g.openWaits(); open != 0 {
				t.Errorf("%d waits left open, want none", open)
			}
		})
	}
}

// A child that never starts leaves no wait behind.
func TestSendWaitsForgetASpawnThatDoesNotStart(t *testing.T) {
	t.Parallel()
	r, _ := newFuncRig(t, func(context.Context, models.ModelRequest) (testkit.Script, error) {
		return testkit.Text("ok"), nil
	}, func(c *testConfig) {
		c.Registry = pinsWith(func(models.SessionID, string) (func(), error) { return nil, errors.New("no room") })
	})
	res, err := r.h.runSpawn(t.Context(), models.ToolUse{
		SessionID: models.SessionID(r.create(t.TempDir()).ID), Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "task"}),
	}, func(string) {})
	if err != nil || res.Status != models.ToolResultStatusFailed || !strings.Contains(res.SafeError, "no room") {
		t.Fatalf("spawn = %+v err=%v, want it refused by Pin", res, err)
	}
	if waits := (&sendGroup{rig: r}).openWaits(); waits != 0 {
		t.Errorf("%d waits left open, want none", waits)
	}
}

// Parallel waits between the same Sessions double the paths at every step, and
// the search for a circle still visits each Session once.
func TestSendWaitsVisitEachSessionOnce(t *testing.T) {
	t.Parallel()
	const steps = 64
	waits := newSendWaits()
	id := func(i int) string { return fmt.Sprintf("session-%d", i) }
	for i := range steps {
		for range 2 {
			if _, ok := waits.begin(id(i), id(i+1)); !ok {
				t.Fatalf("begin refused step %d", i)
			}
		}
	}
	if _, ok := waits.begin("outside", id(0)); !ok {
		t.Error("begin refused a Session outside the circle")
	}
	if _, ok := waits.begin(id(steps), id(0)); ok {
		t.Error("begin let the last Session wait for the first")
	}
}

// Whoever settles a wait first settles it alone, and a reply that was accepted
// is never lost to the timeout it raced.
func TestSendWaitsSettleOnce(t *testing.T) {
	t.Parallel()
	waits := newSendWaits()
	for range 200 {
		wait, ok := waits.begin("caller", "peer")
		if !ok {
			t.Fatal("begin refused a first wait")
		}
		var accepted atomic.Int32
		var replies sync.WaitGroup
		for range 4 {
			replies.Go(func() {
				if waits.reply(wait.token, "peer", "caller", "pong") {
					accepted.Add(1)
				}
			})
		}
		outcome, settled := waits.end(wait)
		replies.Wait()
		if want := accepted.Load() == 1; settled != want || accepted.Load() > 1 || (settled && outcome.reply != "pong") {
			t.Fatalf("%d replies accepted, end = %+v %v", accepted.Load(), outcome, settled)
		}
	}
	if len(waits.open) != 0 {
		t.Errorf("%d waits left open", len(waits.open))
	}
}
