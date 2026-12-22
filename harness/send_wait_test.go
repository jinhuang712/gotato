package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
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

// sendGroup is a rig with Sessions of one collaboration group. The test plays
// their send calls; the model only takes what it is sent.
type sendGroup struct {
	*rig
	ids []string
	// asked holds each message that names a reply_to, once, as a model read it.
	asked chan contract.AgentEnvelope
	// release lets go the models that hold a message with the body "hold", and
	// fail breaks those that hold one with the body "break".
	release, fail func()
}

func newSendGroup(t *testing.T, size int) *sendGroup {
	t.Helper()
	g := &sendGroup{asked: make(chan contract.AgentEnvelope, 16)}
	held, broken := make(chan struct{}), make(chan struct{})
	g.release = sync.OnceFunc(func() { close(held) })
	g.fail = sync.OnceFunc(func() { close(broken) })
	var seen sync.Map
	g.rig, _ = newFuncRig(t, func(ctx context.Context, req models.ModelRequest) (testkit.Script, error) {
		for _, msg := range req.Messages {
			envelope, framed := contract.ParseAgentEnvelope(models.TextOf(msg))
			if !framed || envelope.ReplyTo == "" {
				continue
			}
			if _, again := seen.LoadOrStore(envelope.ReplyTo, true); !again {
				g.asked <- envelope
			}
		}
		user := lastUserText(req)
		if peer, asks := strings.CutPrefix(user, "wait for "); asks && !lastIsToolResult(req) {
			args := contract.SendArgs{To: peer, Message: "hold", Mode: contract.SendModeWait}
			return testkit.ToolCalls(models.ToolCall{ID: "ask", ToolID: contract.ToolSend, Arguments: sendCallJSON(t, args)}), nil
		}
		var gate <-chan struct{}
		switch {
		case strings.HasSuffix(user, "\nhold"):
			gate = held
		case strings.HasSuffix(user, "\nbreak"):
			gate = broken
		default:
			return testkit.Text("took it"), nil
		}
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if gate == broken {
			return nil, errors.New("the provider is down")
		}
		return testkit.Text("took it"), nil
	}, nil)
	for range size {
		id := g.create(t.TempDir()).ID
		if err := g.h.runner.SetMetadata(t.Context(), id, map[string]string{contract.SessionCollabGroup: "group"}); err != nil {
			t.Fatalf("join the group: %v", err)
		}
		g.h.forget(id)
		g.ids = append(g.ids, id)
	}
	return g
}

// send plays one send call. Every call has the same provider call ID.
func (g *sendGroup) send(ctx context.Context, from string, args contract.SendArgs) (models.ToolResult, string) {
	g.t.Helper()
	res, err := g.h.runSend(ctx, models.ToolUse{
		SessionID: models.SessionID(from), CallID: "call_0", Arguments: sendCallJSON(g.t, args),
	}, nil)
	if err != nil {
		g.t.Errorf("send: %v", err)
	}
	if res.Status != models.ToolResultStatusOK {
		return res, res.SafeError
	}
	return res, res.Content[0].Text
}

// sendResult is what a send call returned.
type sendResult struct {
	models.ToolResult
	text string
}

// ask starts a send in wait mode and returns, once the target's model has read
// the message, that message and where the result will be.
func (g *sendGroup) ask(ctx context.Context, from, to, message string) (contract.AgentEnvelope, <-chan sendResult) {
	g.t.Helper()
	done := make(chan sendResult, 1)
	go func() {
		res, text := g.send(ctx, from, contract.SendArgs{To: to, Message: message, Mode: contract.SendModeWait})
		done <- sendResult{res, text}
	}()
	select {
	case envelope := <-g.asked:
		return envelope, done
	case <-time.After(waitFor):
		g.t.Fatalf("the target never read the message; %d sends returned", len(done))
		return contract.AgentEnvelope{}, nil
	}
}

// result waits for the send call.
func (g *sendGroup) result(done <-chan sendResult) sendResult {
	g.t.Helper()
	select {
	case res := <-done:
		return res
	case <-time.After(waitFor):
		g.t.Fatal("the send never returned")
		return sendResult{}
	}
}

// refused fails the test unless the call was refused, at once, with a text that
// holds want.
func (g *sendGroup) refused(what, from string, args contract.SendArgs, want string) {
	g.t.Helper()
	ctx, cancel := context.WithTimeout(g.t.Context(), waitFor)
	defer cancel()
	if res, text := g.send(ctx, from, args); res.Status != models.ToolResultStatusFailed || !strings.Contains(text, want) {
		g.t.Errorf("%s = %s %q, want failed with %q", what, res.Status, text, want)
	}
}

// openWaits is how many sends and spawn calls wait.
func (g *sendGroup) openWaits() int {
	g.h.orch.waits.mu.Lock()
	defer g.h.orch.waits.mu.Unlock()
	return len(g.h.orch.waits.open) + len(g.h.orch.waits.spawns)
}

// ranNothing fails the test when the Session ever had a Run.
func (g *sendGroup) ranNothing(id string) {
	g.t.Helper()
	for _, event := range g.storedOf(id) {
		if _, started := event.(core.RunStarted); started {
			g.t.Errorf("session %s had a Run, want the reply as a tool result alone", id)
			return
		}
	}
}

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
	eventually(t, "every Run ended", func() bool {
		return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 && r.h.Runner().ActiveRuns() == 0
	})
	asked, text := r.findToolResult(parent.ID, "ask")
	if asked == nil || asked.Status != models.ToolResultStatusOK || text != "port 8080" {
		t.Fatalf("ask = %+v %q, want the reply itself", asked, text)
	}
	if asked.Metadata[contract.MetaExpect] != contract.SendExpectMustRespond || asked.Metadata[contract.MetaReplyTo] == "" {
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
				eventually(g.t, "the target is idle", func() bool { return !g.h.isAdmitted(peer) })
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
				eventually(t, "the target completes its Run", func() bool { return g.runsEnded(peer, core.RunStatusCompleted) == 1 })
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
	case <-time.After(waitFor):
		t.Fatal("the target never read the message")
	}
	if status := g.stop(caller); status/100 != 2 {
		t.Fatalf("stop = %d", status)
	}
	eventually(t, "the caller is stopped", func() bool { return g.runsEnded(caller, core.RunStatusCanceled) == 1 })
	stored, text := g.findToolResult(caller, "ask")
	if stored == nil || stored.Status != models.ToolResultStatusCanceled ||
		!strings.Contains(text, "delivered to "+peer) || !strings.Contains(text, "reply is missing: this call was canceled") {
		t.Errorf("stored result = %+v %q, want canceled, delivered and the reply missing", stored, text)
	}
	if open := g.openWaits(); open != 0 {
		t.Errorf("%d sends still wait, want none", open)
	}
	g.release()
	eventually(t, "the target completes its Run", func() bool { return g.runsEnded(peer, core.RunStatusCompleted) == 1 })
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
			eventually(g.t, "the target is idle", func() bool {
				return g.runsEnded(peer, core.RunStatusCompleted) == 1 && !g.h.isAdmitted(peer)
			})
		}},
		{"failed with a message left", "break", func(g *sendGroup, caller, peer string) {
			next := contract.SendArgs{To: peer, Message: "hold", Delivery: contract.SendDeliveryQueue}
			if res, text := g.send(g.t.Context(), caller, next); res.Status != models.ToolResultStatusOK {
				g.t.Fatalf("queue = %s %q", res.Status, text)
			}
			g.fail()
			eventually(g.t, "the next Run follows", func() bool {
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
	g.h.orch.markHumanStopped(stopped)
	if err := g.h.runner.SetMetadata(t.Context(), disabled, map[string]string{contract.SessionNoSubagents: "true"}); err != nil {
		t.Fatal(err)
	}
	g.h.forget(disabled)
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
		g.h.orch.takeAutoActivity(peer)
	}
	g.refused("wait past the activity limit", caller, contract.SendArgs{To: peer, Message: "hello", Mode: wait}, "autonomous activity limit")
	if open := g.openWaits(); open != 0 {
		t.Errorf("%d sends wait, want none", open)
	}
	for _, id := range g.ids {
		g.ranNothing(id)
	}
}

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
	g.h.orch.mu.Lock()
	if spent := g.h.orch.autoActivity[a]; spent != 0 {
		t.Errorf("the refused sends cost their target %d activity, want none", spent)
	}
	g.h.orch.mu.Unlock()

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
			return testkit.ToolCalls(models.ToolCall{ID: "sp", ToolID: contract.ToolSpawn, Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "child-task"})}), nil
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
	eventually(t, "the caller completes", func() bool { return r.runsEnded(caller.ID, core.RunStatusCompleted) == 1 })
	r.wantSpawnReport(caller.ID, "sp", "done")
	spawned, _ := r.findToolResult(caller.ID, "sp")
	asked, text := r.findToolResult(spawned.Metadata[contract.MetaSessionID], "ask")
	if asked == nil || asked.Status != models.ToolResultStatusFailed || !strings.Contains(text, "waiting for you") {
		t.Errorf("ask = %+v %q, want it refused", asked, text)
	}
}

// spawn starts a child of caller whose model holds its Run, and returns once it
// runs, with the child and where the result of the call will be.
func (g *sendGroup) spawn(ctx context.Context, caller string) (string, <-chan models.ToolResult) {
	g.t.Helper()
	done := make(chan models.ToolResult, 1)
	go func() {
		res, err := g.h.runSpawn(ctx, models.ToolUse{
			SessionID: models.SessionID(caller), CallID: "call_0", Arguments: spawnCallJSON(g.t, contract.SpawnArgs{Prompt: "hold"}),
		}, func(string) {})
		if err != nil {
			g.t.Errorf("spawn: %v", err)
		}
		done <- res
	}()
	var child string
	eventually(g.t, "the child runs", func() bool {
		for _, helper := range g.h.listHelpersOf(g.t.Context(), caller) {
			child = helper
		}
		return child != "" && g.h.isRunning(child)
	})
	return child, done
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
			case <-time.After(waitFor):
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
		c.Pin = func(models.SessionID, string) (func(), error) { return nil, errors.New("no room") }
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
	if limit := fmt.Sprintf("%.0fs", sendWaitTimeout.Seconds()); !strings.Contains(spec.Description, limit) {
		t.Errorf("description %q does not state the limit of %s", spec.Description, limit)
	}
}
