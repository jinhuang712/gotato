package harness

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func sendCallJSON(t *testing.T, args contract.SendArgs) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatalf("marshal send args: %v", err)
	}
	return raw
}

type sendTestState struct {
	mu              sync.Mutex
	peerID          string
	peerStarted     chan struct{}
	peerInterrupted chan struct{}
	peerSawSteer    chan struct{}
	peerSawQueue    chan struct{}
	parentGotReply  chan struct{}
}

func (s *sendTestState) target() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.peerID
}

func (s *sendTestState) handleModel(t *testing.T, ctx context.Context, req models.ModelRequest) (testkit.Script, error) {
	t.Helper()
	user := lastUserText(req)
	atResult := lastIsToolResult(req)
	switch {
	case strings.Contains(user, "boot-peer") && !atResult:
		return testkit.ToolCalls(models.ToolCall{
			ID: "sp-peer", ToolID: contract.ToolSpawn,
			Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "peer-boot", Mode: contract.SpawnModeDetach}),
		}), nil
	case strings.Contains(user, "boot-peer"):
		return testkit.Text("booted"), nil
	case strings.Contains(user, "peer-boot"):
		signalOnce(s.peerStarted)
		<-ctx.Done()
		signalOnce(s.peerInterrupted)
		return nil, ctx.Err()
	case strings.Contains(user, "cut-now"):
		return testkit.Text("after-interrupt"), nil
	case strings.Contains(user, "steer-note"):
		signalOnce(s.peerSawSteer)
		return testkit.Text("after-steer"), nil
	case strings.Contains(user, "queue-note"):
		signalOnce(s.peerSawQueue)
		return testkit.Text("after-queue"), nil
	case strings.Contains(user, "ask-reply") && !atResult:
		origin := extractOriginFromEnvelope(user)
		return testkit.ToolCalls(models.ToolCall{
			ID: "reply-back", ToolID: contract.ToolSend,
			Arguments: sendCallJSON(t, contract.SendArgs{To: origin, Message: "pong-from-peer", Expect: contract.SendExpectNotifyOnly}),
		}), nil
	case strings.Contains(user, "ask-reply"):
		return testkit.Text("replied"), nil
	case strings.Contains(user, "pong-from-peer"):
		signalOnce(s.parentGotReply)
		return testkit.Text("parent-acked-pong"), nil
	case strings.Contains(user, "do-interrupt") && !atResult:
		return testkit.ToolCalls(models.ToolCall{
			ID: "snd-int", ToolID: contract.ToolSend,
			Arguments: sendCallJSON(t, contract.SendArgs{To: s.target(), Message: "cut-now", Delivery: contract.SendDeliveryInterrupt}),
		}), nil
	case strings.Contains(user, "do-must-respond") && !atResult:
		return testkit.ToolCalls(models.ToolCall{
			ID: "snd-req", ToolID: contract.ToolSend,
			Arguments: sendCallJSON(t, contract.SendArgs{
				To: s.target(), Message: "ask-reply", Delivery: contract.SendDeliveryInterrupt, Expect: contract.SendExpectMustRespond,
			}),
		}), nil
	default:
		return testkit.Text("ok"), nil
	}
}

func signalOnce(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func TestSendSteerInterruptQueueAndMustRespond(t *testing.T) {
	t.Parallel()
	st := &sendTestState{
		peerStarted:     make(chan struct{}, 1),
		peerInterrupted: make(chan struct{}, 1),
		peerSawSteer:    make(chan struct{}, 1),
		peerSawQueue:    make(chan struct{}, 1),
		parentGotReply:  make(chan struct{}, 1),
	}
	r, _ := newFuncRig(t, func(ctx context.Context, req models.ModelRequest) (testkit.Script, error) {
		return st.handleModel(t, ctx, req)
	}, nil)

	parent := r.create(t.TempDir())
	if status, _ := r.prompt(parent.ID, contract.Prompt{Text: "boot-peer"}); status != http.StatusAccepted {
		t.Fatalf("boot prompt = %d", status)
	}
	testkit.Eventually(t, "boot done", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })
	<-st.peerStarted

	spPeer, _ := r.findToolResult(parent.ID, "sp-peer")
	peerID := spPeer.Metadata[contract.MetaSessionID]
	st.mu.Lock()
	st.peerID = peerID
	st.mu.Unlock()

	if status, _ := r.prompt(parent.ID, contract.Prompt{Text: "do-interrupt"}); status != http.StatusAccepted {
		t.Fatalf("interrupt prompt = %d", status)
	}
	<-st.peerInterrupted
	testkit.Eventually(t, "peer settled after interrupt", func() bool { return r.runsEnded(peerID, core.RunStatusCompleted) >= 1 })

	sends := func(what, message, delivery string) {
		t.Helper()
		res, err := r.h.runSend(t.Context(), models.ToolUse{
			SessionID: models.SessionID(parent.ID),
			Arguments: sendCallJSON(t, contract.SendArgs{To: peerID, Message: message, Delivery: delivery}),
		}, nil)
		if err != nil || res.Status != models.ToolResultStatusOK {
			t.Fatalf("%s send = %+v err=%v", what, res, err)
		}
	}
	sends("steer", "steer-note", contract.SendDeliverySteer)
	<-st.peerSawSteer

	sends("queue", "queue-note", contract.SendDeliveryQueue)
	<-st.peerSawQueue
	testkit.Eventually(t, "peer idle before must_respond", func() bool { return !r.h.isRunning(peerID) })

	if status, _ := r.prompt(parent.ID, contract.Prompt{Text: "do-must-respond"}); status != http.StatusAccepted {
		t.Fatalf("must_respond prompt = %d", status)
	}
	<-st.parentGotReply
	testkit.Eventually(t, "parent and peer idle after reply", func() bool {
		return !r.h.isRunning(parent.ID) && !r.h.isRunning(peerID) && r.h.Runner().ActiveRuns() == 0
	})
	requireAskedBy(t, r.storedOf(peerID), parent.ID)
}

// requireAskedBy fails unless each Run and each message of a Session names a
// request of the Agent from, so a Client takes none of them for the person's.
func requireAskedBy(t *testing.T, events []core.Event, from string) {
	t.Helper()
	queued := 0
	for _, event := range events {
		request := contract.AgentRequestID(from)
		switch e := event.(type) {
		case core.RunStarted:
			request = e.RequestID
		case core.MessageQueued:
			queued++
			request = e.RequestID
		}
		if request != contract.AgentRequestID(from) {
			t.Errorf("%s names the request %q, want one of the Agent %s", event.Kind(), request, from)
		}
	}
	if queued == 0 {
		t.Error("no message waited, so the test proves nothing of one that does")
	}
}

// A caller follows up on a helper it waited for, knowing it only by the text of
// the spawn result. The helper still has its context, so it answers with a
// detail its report left out.
func TestSendFollowsUpOnAWaitSpawnByItsResultText(t *testing.T) {
	t.Parallel()
	const detail = "retry-budget-7"
	spawnResult := regexp.MustCompile(`^\[spawn session=([^\s\]]+)\]\nhelper-report$`)
	probe := testkit.NewFakeTool("helper_probe", detail)
	replies := make(chan contract.AgentEnvelope, 1)
	unaddressed := make(chan string, 1)
	call := func(id models.ToolCallID, tool string, args any) (testkit.Script, error) {
		raw, err := json.Marshal(args)
		return testkit.ToolCalls(models.ToolCall{ID: id, ToolID: tool, Arguments: raw}), err
	}
	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		results := testkit.ToolResults(req)
		envelope, framed := contract.ParseAgentEnvelope(lastUserText(req))
		isParent := strings.Contains(testkit.UserText(req), "ask-helper")
		switch {
		case isParent && framed:
			replies <- envelope
			return testkit.Text("parent-done"), nil
		case isParent && len(results) == 0:
			return call("sp", contract.ToolSpawn, contract.SpawnArgs{Prompt: "helper-task"})
		case isParent && len(results) == 1:
			match := spawnResult.FindStringSubmatch(results[0])
			if match == nil {
				unaddressed <- results[0]
				return testkit.Text("parent-gave-up"), nil
			}
			return call("ask", contract.ToolSend, contract.SendArgs{To: match[1], Message: "what did the probe say?", Expect: contract.SendExpectMustRespond})
		case isParent:
			return testkit.Text("parent-waiting"), nil
		case lastIsToolResult(req):
			return testkit.Text("helper-report"), nil
		case framed:
			return call("reply", contract.ToolSend, contract.SendArgs{To: envelope.From, Message: "probe said " + strings.Join(results, "|")})
		default:
			return call("probe", "helper_probe", struct{}{})
		}
	}, func(c *testConfig) { c.Tools = []models.Tool{probe} })

	parent := r.create(t.TempDir())
	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "ask-helper"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	select {
	case text := <-unaddressed:
		t.Fatalf("spawn result = %q, want the line [spawn session=<id>] and then the report", text)
	case reply := <-replies:
		// One use of the probe: the helper answered from its context, and is the Session that reported.
		uses := probe.Uses()
		if len(uses) != 1 || reply.From != string(uses[0].SessionID) || reply.Body != "probe said "+detail {
			t.Errorf("reply = %+v, probe uses = %+v, want %q from the one Session that probed", reply, uses, detail)
		}
	case <-time.After(testkit.HangLimit):
		_, sent := r.findToolResult(parent.ID, "ask")
		t.Fatalf("no reply from the helper; the follow-up send answered %q", sent)
	}
	testkit.Eventually(t, "runs settled", func() bool { return r.h.Runner().ActiveRuns() == 0 })
}

func lastIsToolResult(req models.ModelRequest) bool {
	return len(req.Messages) > 0 && req.Messages[len(req.Messages)-1].Role == models.RoleToolResult
}

func lastUserText(req models.ModelRequest) string {
	for _, m := range slices.Backward(req.Messages) {
		if m.Role == models.RoleUser {
			return models.TextOf(m)
		}
	}
	return ""
}

func extractOriginFromEnvelope(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		if env, ok := contract.ParseAgentEnvelope(line + "\nbody"); ok && env.From != "" {
			return env.From
		}
	}
	return ""
}

func TestSendACLHumanStoppedAndAutoActivityCap(t *testing.T) {
	t.Parallel()
	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := testkit.UserText(req)
		if strings.Contains(user, "make-peer") && len(testkit.ToolResults(req)) == 0 {
			return testkit.ToolCalls(models.ToolCall{
				ID:        "sp1",
				ToolID:    contract.ToolSpawn,
				Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "peer-hi", Mode: contract.SpawnModeDetach}),
			}), nil
		}
		return testkit.Text("ok"), nil
	}, nil)

	ws := t.TempDir()
	parent := r.create(ws)
	outsider := r.create(ws)
	if status, _ := r.prompt(parent.ID, contract.Prompt{Text: "make-peer"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	testkit.Eventually(t, "parent done", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })
	sp1, _ := r.findToolResult(parent.ID, "sp1")
	peerID := sp1.Metadata[contract.MetaSessionID]
	testkit.Eventually(t, "peer done", func() bool { return r.runsEnded(peerID, core.RunStatusCompleted) == 1 })

	// Cross-group send rejected.
	res, err := r.h.runSend(t.Context(), models.ToolUse{
		SessionID: models.SessionID(parent.ID),
		Arguments: sendCallJSON(t, contract.SendArgs{To: outsider.ID, Message: "hi"}),
	}, nil)
	if err != nil || res.Status != models.ToolResultStatusFailed || !strings.Contains(res.SafeError, "same collaboration group") {
		t.Fatalf("cross-group send = %+v err=%v", res, err)
	}

	// Self-send rejected.
	res, _ = r.h.runSend(t.Context(), models.ToolUse{
		SessionID: models.SessionID(parent.ID),
		Arguments: sendCallJSON(t, contract.SendArgs{To: parent.ID, Message: "self"}),
	}, nil)
	if res.Status != models.ToolResultStatusFailed || !strings.Contains(res.SafeError, "same session") {
		t.Fatalf("self-send = %+v", res)
	}

	// Human-stopped target rejected.
	r.h.stopByPerson(t, peerID)
	res, _ = r.h.runSend(t.Context(), models.ToolUse{
		SessionID: models.SessionID(parent.ID),
		Arguments: sendCallJSON(t, contract.SendArgs{To: peerID, Message: "wake"}),
	}, nil)
	if res.Status != models.ToolResultStatusFailed || !strings.Contains(res.SafeError, "stopped by the user") {
		t.Fatalf("human-stopped send = %+v", res)
	}
	r.h.keep(peerID, map[string]string{contract.SessionHumanStopped: ""})

	// Autonomous activity cap blocks further sends until human input resets it.
	for range maxAutoActivity {
		if !r.h.sessions.takeActivity(peerID) {
			t.Fatal("expected takeAutoActivity to succeed before cap")
		}
	}
	res, _ = r.h.runSend(t.Context(), models.ToolUse{
		SessionID: models.SessionID(parent.ID),
		Arguments: sendCallJSON(t, contract.SendArgs{To: peerID, Message: "over-cap"}),
	}, nil)
	if res.Status != models.ToolResultStatusFailed || !strings.Contains(res.SafeError, "autonomous activity limit") {
		t.Fatalf("auto-activity cap send = %+v", res)
	}

	if status, _ := r.prompt(peerID, contract.Prompt{Text: "human-reset"}); status != http.StatusAccepted {
		t.Fatalf("human prompt = %d", status)
	}
	testkit.Eventually(t, "peer human reset done", func() bool { return r.runsEnded(peerID, core.RunStatusCompleted) >= 2 })
	res, _ = r.h.runSend(t.Context(), models.ToolUse{
		SessionID: models.SessionID(parent.ID),
		Arguments: sendCallJSON(t, contract.SendArgs{To: peerID, Message: "after-reset"}),
	}, nil)
	if res.Status != models.ToolResultStatusOK {
		t.Fatalf("send after human reset = %+v", res)
	}
	testkit.Eventually(t, "peer idle after send", func() bool {
		return !r.h.isRunning(peerID) && r.h.Runner().ActiveRuns() == 0
	})
}
