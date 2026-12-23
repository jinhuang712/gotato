package harness

import (
	"context"
	"errors"
	"strings"
	"sync"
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
		g.h.sessions.forget(id)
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
	case <-time.After(testkit.HangLimit):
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
	case <-time.After(testkit.HangLimit):
		g.t.Fatal("the send never returned")
		return sendResult{}
	}
}

// refused fails the test unless the call was refused, at once, with a text that
// holds want.
func (g *sendGroup) refused(what, from string, args contract.SendArgs, want string) {
	g.t.Helper()
	ctx, cancel := context.WithTimeout(g.t.Context(), testkit.HangLimit)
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
	testkit.Eventually(g.t, "the child runs", func() bool {
		helpers, err := g.h.helpersOf(g.t.Context(), caller)
		if err != nil {
			g.t.Fatal(err)
		}
		for _, helper := range helpers {
			child = helper
		}
		return child != "" && g.h.isRunning(child)
	})
	return child, done
}
