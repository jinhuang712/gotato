package harness

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// A model that asks with mode wait reads the answer as the result of that
// call. The peer's model knows the call to make from its message alone.
func TestSendWaitReturnsTheReplyAsItsToolResult(t *testing.T) {
	t.Parallel()
	started := regexp.MustCompile(`^Started independent session (\S+)\.$`)
	hinted := regexp.MustCompile(`send\(to="([^"]+)", reply_to="([^"]+)", message=\.\.\.\)`)
	call := func(id models.ToolCallID, tool string, args any) (testkit.Script, error) {
		raw, err := json.Marshal(args)
		return testkit.ToolCalls(models.ToolCall{ID: id, ToolID: tool, Arguments: raw}), err
	}
	r, fm := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		results, user := testkit.ToolResults(req), lastUserText(req)
		switch {
		case strings.Contains(user, "ask-peer") && len(results) == 0:
			return call("sp", contract.ToolSpawn, contract.SpawnArgs{Prompt: "peer-boot", Mode: contract.SpawnModeDetach})
		case strings.Contains(user, "ask-peer") && len(results) == 1:
			match := started.FindStringSubmatch(results[0])
			if match == nil {
				return testkit.Text("no peer in " + results[0]), nil
			}
			return call("ask", contract.ToolSend, contract.SendArgs{To: match[1], Message: "which port?", Mode: contract.SendModeWait})
		case strings.Contains(user, "ask-peer"):
			return testkit.Text("the peer said " + results[1]), nil
		case strings.Contains(user, "which port?") && !lastIsToolResult(req):
			match := hinted.FindStringSubmatch(user)
			if match == nil {
				return testkit.Text("no reply call in " + user), nil
			}
			return call("reply", contract.ToolSend, contract.SendArgs{To: match[1], ReplyTo: match[2], Message: "port 8080"})
		default:
			return testkit.Text("ok"), nil
		}
	}, nil)

	parent := r.create(t.TempDir())
	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "ask-peer"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "every Run ended", func() bool {
		return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 && r.h.Runner().ActiveRuns() == 0
	})
	asked, text := r.findToolResult(parent.ID, "ask")
	if asked == nil || asked.Status != models.ToolResultStatusOK || text != "port 8080" {
		t.Fatalf("ask = %+v %q, want the reply itself", asked, text)
	}
	if asked.Metadata[contract.MetaExpect] != string(contract.SendExpectMustRespond) || asked.Metadata[contract.MetaReplyTo] == "" {
		t.Errorf("ask metadata = %v, want must_respond and its reply_to", asked.Metadata)
	}
	peerID := asked.Metadata[contract.MetaTarget]
	if reply, text := r.findToolResult(peerID, "reply"); reply == nil || reply.Status != models.ToolResultStatusOK {
		t.Errorf("reply = %+v %q, want ok", reply, text)
	}
	// The reply is the tool result and nothing else: no message, no second Run.
	for _, req := range fm.Requests() {
		if user := testkit.UserText(req); strings.Contains(user, "port 8080") {
			t.Errorf("a model read the reply as a message: %q", user)
		}
	}
	if got := r.runsEnded(parent.ID, core.RunStatusCompleted); got != 1 {
		t.Errorf("the parent had %d Runs, want 1", got)
	}
}

// Each reply reaches the call whose reply_to it names, whatever the order, and
// only from the Session that was asked to the one that asks.
func TestSendWaitMatchesEachReplyToItsCall(t *testing.T) {
	t.Parallel()
	g := newSendGroup(t, 3)
	caller, peer, other := g.ids[0], g.ids[1], g.ids[2]
	first, firstDone := g.ask(t.Context(), caller, peer, "first?")
	second, secondDone := g.ask(t.Context(), caller, peer, "second?")
	if first.ReplyTo == second.ReplyTo || first.Body != "first?" || second.Body != "second?" {
		t.Fatalf("asked %+v and %+v, want a reply_to for each", first, second)
	}

	const noWait = "matches no send waiting"
	g.refused("reply of a Session not asked", other, contract.SendArgs{To: caller, ReplyTo: first.ReplyTo, Message: "forged"}, noWait)
	g.refused("reply to a Session that does not ask", peer, contract.SendArgs{To: other, ReplyTo: first.ReplyTo, Message: "astray"}, noWait)
	g.refused("reply to no call", peer, contract.SendArgs{To: caller, ReplyTo: "call_0", Message: "guess"}, noWait)
	if open := g.openWaits(); open != 2 {
		t.Fatalf("%d sends wait after the refused replies, want 2", open)
	}

	for _, reply := range []struct {
		to   contract.AgentEnvelope
		done <-chan sendResult
		text string
	}{{second, secondDone, "two"}, {first, firstDone, "one"}} {
		args := contract.SendArgs{To: caller, ReplyTo: reply.to.ReplyTo, Message: reply.text}
		if res, text := g.send(t.Context(), peer, args); res.Status != models.ToolResultStatusOK {
			t.Fatalf("reply %q = %s %q", reply.text, res.Status, text)
		}
		if res := g.result(reply.done); res.Status != models.ToolResultStatusOK || res.text != reply.text {
			t.Errorf("%q returned %s %q, want %q", reply.to.Body, res.Status, res.text, reply.text)
		}
		g.refused("second reply", peer, args, noWait)
	}
	if open := g.openWaits(); open != 0 {
		t.Errorf("%d sends still wait, want none", open)
	}
	g.ranNothing(caller)
	g.ranNothing(other)
}

// A wait ends without a reply for each of these reasons. It says the message
// was delivered, leaves nothing behind, and refuses the reply that comes late.
func TestSendWaitEndsWithoutAReply(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		message string
		end     func(g *sendGroup, peer string, cancel context.CancelFunc)
		status  models.ToolResultStatus
		want    string
		// timeout replaces the limit of the wait, when set.
		timeout time.Duration
		// runsOn says the target still works on the message afterwards.
		runsOn bool
	}{
		{
			name: "timeout", message: "hold", status: models.ToolResultStatusFailed, want: "none arrived within 50ms",
			end:     func(*sendGroup, string, context.CancelFunc) {},
			timeout: 50 * time.Millisecond, runsOn: true,
		},
		{
			name: "caller canceled", message: "hold", status: models.ToolResultStatusCanceled, want: "canceled",
			end:    func(_ *sendGroup, _ string, cancel context.CancelFunc) { cancel() },
			runsOn: true,
		},
		{
			name: "target stopped", message: "hold", status: models.ToolResultStatusFailed, want: "stopped by the user",
			end: func(g *sendGroup, peer string, _ context.CancelFunc) { g.stop(peer) },
		},
		{
			name: "target failed", message: "break", status: models.ToolResultStatusFailed, want: "the Run it started ended with failed",
			end: func(g *sendGroup, _ string, _ context.CancelFunc) { g.fail() },
		},
		{
			name: "target deleted", message: "hello", status: models.ToolResultStatusFailed, want: "deleted",
			end: func(g *sendGroup, peer string, _ context.CancelFunc) {
				testkit.Eventually(g.t, "the target is idle", func() bool { return !g.h.isAdmitted(peer) })
				if code := g.do(http.MethodDelete, path(contract.RuntimeRouteSession, peer), nil, nil); code/100 != 2 {
					g.t.Errorf("delete = %d", code)
				}
			},
		},
		{
			name: "daemon shutting down", message: "hello", status: models.ToolResultStatusFailed, want: "shutting down",
			end: func(g *sendGroup, _ string, _ context.CancelFunc) { g.h.beginDrain() },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := newSendGroup(t, 2)
			defer g.release()
			caller, peer := g.ids[0], g.ids[1]
			if tc.timeout != 0 {
				g.h.orch.waits.timeout = tc.timeout
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			asked, done := g.ask(ctx, caller, peer, tc.message)
			tc.end(g, peer, cancel)
			res := g.result(done)
			if res.Status != tc.status || !strings.Contains(res.text, tc.want) ||
				!strings.Contains(res.text, "delivered to "+peer) || !strings.Contains(res.text, "reply is missing") {
				t.Errorf("send = %s %q, want %s: delivered, reply missing, %q", res.Status, res.text, tc.status, tc.want)
			}
			if open := g.openWaits(); open != 0 {
				t.Errorf("%d sends still wait, want none", open)
			}
			late, text := g.send(t.Context(), peer, contract.SendArgs{To: caller, ReplyTo: asked.ReplyTo, Message: "late"})
			if late.Status != models.ToolResultStatusFailed {
				t.Errorf("late reply = %s %q, want failed", late.Status, text)
			}
			g.ranNothing(caller)
			if tc.runsOn {
				// The wait ended, not the work it asked for.
				g.release()
				testkit.Eventually(t, "the target completes its Run", func() bool { return g.runsEnded(peer, core.RunStatusCompleted) == 1 })
			}
		})
	}
}

// Stopping the caller ends its call as canceled, and the stored result still
// says that the message went out, so the next Run does not send it again.
func TestSendWaitStoppedWithItsRunStillSaysItWasDelivered(t *testing.T) {
	t.Parallel()
	g := newSendGroup(t, 2)
	defer g.release()
	caller, peer := g.ids[0], g.ids[1]
	if status, code := g.prompt(caller, contract.Prompt{Text: "wait for " + peer}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	select {
	case <-g.asked:
	case <-time.After(testkit.HangLimit):
		t.Fatal("the target never read the message")
	}
	if status := g.stop(caller); status/100 != 2 {
		t.Fatalf("stop = %d", status)
	}
	testkit.Eventually(t, "the caller is stopped", func() bool { return g.runsEnded(caller, core.RunStatusCanceled) == 1 })
	stored, text := g.findToolResult(caller, "ask")
	if stored == nil || stored.Status != models.ToolResultStatusCanceled ||
		!strings.Contains(text, "delivered to "+peer) || !strings.Contains(text, "reply is missing: this call was canceled") {
		t.Errorf("stored result = %+v %q, want canceled, delivered and the reply missing", stored, text)
	}
	if open := g.openWaits(); open != 0 {
		t.Errorf("%d sends still wait, want none", open)
	}
	g.release()
	testkit.Eventually(t, "the target completes its Run", func() bool { return g.runsEnded(peer, core.RunStatusCompleted) == 1 })
}

// A Run that ends does not end the wait while a reply may still come: what a
// completed Run wrote is no reply, and a Run that follows a failed one has
// read the message too.
func TestSendWaitOutlivesTheRunItStarted(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		message string
		// end ends the Run the message started.
		end func(g *sendGroup, caller, peer string)
	}{
		{"completed without a reply", "hello", func(g *sendGroup, _, peer string) {
			testkit.Eventually(g.t, "the target is idle", func() bool {
				return g.runsEnded(peer, core.RunStatusCompleted) == 1 && !g.h.isAdmitted(peer)
			})
		}},
		{"failed with a message left", "break", func(g *sendGroup, caller, peer string) {
			next := contract.SendArgs{To: peer, Message: "hold", Delivery: contract.SendDeliveryQueue}
			if res, text := g.send(g.t.Context(), caller, next); res.Status != models.ToolResultStatusOK {
				g.t.Fatalf("queue = %s %q", res.Status, text)
			}
			g.fail()
			testkit.Eventually(g.t, "the next Run follows", func() bool {
				return g.runsEnded(peer, core.RunStatusFailed) == 1 && g.h.isRunning(peer)
			})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := newSendGroup(t, 2)
			defer g.release()
			caller, peer := g.ids[0], g.ids[1]
			asked, done := g.ask(t.Context(), caller, peer, tc.message)
			tc.end(g, caller, peer)
			// Long enough for the outcome of the Run to reach the wait.
			select {
			case res := <-done:
				t.Fatalf("send = %s %q, want it to wait on", res.Status, res.text)
			case <-time.After(100 * time.Millisecond):
			}
			if res, text := g.send(t.Context(), peer, contract.SendArgs{To: caller, ReplyTo: asked.ReplyTo, Message: "at last"}); res.Status != models.ToolResultStatusOK {
				t.Fatalf("reply = %s %q", res.Status, text)
			}
			if res := g.result(done); res.Status != models.ToolResultStatusOK || res.text != "at last" {
				t.Errorf("send = %s %q, want the reply", res.Status, res.text)
			}
		})
	}
}

// A call that contradicts itself, or a target that cannot answer, is refused
// before anything is delivered.
func TestSendWaitRefusesWhatCannotBeAnswered(t *testing.T) {
	t.Parallel()
	g := newSendGroup(t, 4)
	caller, peer, stopped, disabled := g.ids[0], g.ids[1], g.ids[2], g.ids[3]
	outsider := g.create(t.TempDir()).ID
	g.h.stopByPerson(t, stopped)
	if err := g.h.runner.SetMetadata(t.Context(), disabled, map[string]string{contract.SessionNoSubagents: "true"}); err != nil {
		t.Fatal(err)
	}
	g.h.sessions.forget(disabled)
	const wait, token = contract.SendModeWait, "TOKEN"
	for _, tc := range []struct {
		name string
		args contract.SendArgs
		want string
	}{
		{"unknown mode", contract.SendArgs{To: peer, Mode: "sync"}, `invalid mode "sync"`},
		{"wait with notify_only", contract.SendArgs{To: peer, Mode: wait, Expect: contract.SendExpectNotifyOnly}, "omit expect"},
		{"wait with an unknown expect", contract.SendArgs{To: peer, Mode: wait, Expect: "maybe"}, `invalid expect "maybe"`},
		{"reply that waits", contract.SendArgs{To: peer, Mode: wait, ReplyTo: token}, "reply_to"},
		{"reply that asks", contract.SendArgs{To: peer, Expect: contract.SendExpectMustRespond, ReplyTo: token}, "reply_to"},
		{"reply that queues", contract.SendArgs{To: peer, Delivery: contract.SendDeliveryQueue, ReplyTo: token}, "reply_to"},
		{"reply outside the group", contract.SendArgs{To: outsider, ReplyTo: token}, "same collaboration group"},
		{"wait outside the group", contract.SendArgs{To: outsider, Mode: wait}, "same collaboration group"},
		{"wait for itself", contract.SendArgs{To: caller, Mode: wait}, "same session"},
		{"wait for a stopped Session", contract.SendArgs{To: stopped, Mode: wait}, "stopped by the user"},
		{"wait for a Session that cannot send", contract.SendArgs{To: disabled, Mode: wait}, "subagents are disabled"},
	} {
		tc.args.Message = "hello"
		g.refused(tc.name, caller, tc.args, tc.want)
	}
	for range maxAutoActivity {
		g.h.sessions.takeActivity(peer)
	}
	g.refused("wait past the activity limit", caller, contract.SendArgs{To: peer, Message: "hello", Mode: wait}, "autonomous activity limit")
	if open := g.openWaits(); open != 0 {
		t.Errorf("%d sends wait, want none", open)
	}
	for _, id := range g.ids {
		g.ranNothing(id)
	}
}

// The model learns mode and reply_to from the tool alone, and a call without
// them stays valid.
func TestSendToolOffersWaitAndReplyTo(t *testing.T) {
	t.Parallel()
	spec := new(Harness).sendTool().Spec()
	var schema struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(spec.InputSchema, &schema); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(schema.Properties["mode"].Enum, ","); got != "async,wait" {
		t.Errorf("mode enum = %q", got)
	}
	if _, ok := schema.Properties["reply_to"]; !ok {
		t.Error("reply_to is not offered")
	}
	for _, name := range schema.Required {
		if name == "mode" || name == "reply_to" {
			t.Errorf("%s is required", name)
		}
	}
}
