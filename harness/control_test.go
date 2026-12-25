package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/offertest"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func controlCall(t *testing.T, id, session, action string) models.ToolCall {
	t.Helper()
	args, err := json.Marshal(contract.ControlArgs{SessionID: session, Action: action})
	if err != nil {
		t.Fatal(err)
	}
	return models.ToolCall{ID: models.ToolCallID(id), ToolID: contract.ToolControl, Arguments: args}
}

// control plays a control call of the Session from, and returns its text.
func (p *pauseRig) control(from, to, action string) (models.ToolResult, string) {
	p.t.Helper()
	return p.controlIn(p.t, from, to, action)
}

// controlIn is control for the test t, such as a subtest.
func (p *pauseRig) controlIn(t *testing.T, from, to, action string) (models.ToolResult, string) {
	t.Helper()
	call := controlCall(t, "control", to, action)
	res, err := p.h.runControl(t.Context(), models.ToolUse{SessionID: models.SessionID(from), CallID: call.ID, Arguments: call.Arguments}, nil)
	if err != nil {
		t.Fatalf("control: %v", err)
	}
	if res.Status != models.ToolResultStatusOK {
		return res, res.SafeError
	}
	return res, res.Content[0].Text
}

func (p *pauseRig) controls(from, to, action string) string {
	p.t.Helper()
	res, text := p.control(from, to, action)
	if res.Status != models.ToolResultStatusOK {
		p.t.Fatalf("%s %s = %q", action, to, text)
	}
	return text
}

// refusesControl fails the test t unless each action is refused with why and
// leaves the target related, running and paused as it was.
func (p *pauseRig) refusesControl(t *testing.T, from, to, why string, actions ...string) {
	t.Helper()
	type state struct{ mode, pause string }
	now := func() state {
		info, err := p.client.Session(t.Context(), to)
		if err != nil || !info.Running {
			t.Fatalf("target = %+v, %v; want it running", info, err)
		}
		return state{info.SpawnMode, info.Pause}
	}
	before := now()
	for _, action := range actions {
		res, text := p.controlIn(t, from, to, action)
		if res.Status != models.ToolResultStatusFailed || !strings.Contains(text, why) {
			t.Errorf("%s = %s %q, want a refusal with %q", action, res.Status, text, why)
		}
		if after := now(); after != before {
			t.Errorf("a refused %s changed %+v to %+v", action, before, after)
		}
	}
}

func everyAction() []string {
	return []string{contract.ControlPause, contract.ControlResume, contract.ControlTerminate, contract.ControlDetach}
}

// The model pauses, resumes and detaches the helper it spawned with tool calls
// of its own, through call or by name, and a detached helper reports to nobody.
func TestAnAgentControlsItsHelper(t *testing.T) {
	t.Parallel()
	for name, route := range map[string]func(*testing.T, models.ToolCallID, string, any) models.ToolCall{"through call": through, "by name": mcpCall} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			agentControlsItsHelper(t, route)
		})
	}
}

func agentControlsItsHelper(t *testing.T, route func(*testing.T, models.ToolCallID, string, any) models.ToolCall) {
	t.Helper()
	release := make(chan struct{})
	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		if !strings.HasSuffix(lastUserText(req), "lead") {
			if !lastIsToolResult(req) {
				<-release
			}
			return testkit.Text("did it"), nil
		}
		results := testkit.ToolResults(req)
		if len(results) == 0 {
			return testkit.ToolCalls(route(t, "spawn", contract.ToolSpawn, contract.SpawnArgs{Prompt: "help", Mode: contract.SpawnModeNotify})), nil
		}
		helper := strings.Fields(results[0])[3]
		actions := []string{contract.ControlPause, contract.ControlDetach, contract.ControlResume, contract.ControlDetach}
		if done := len(results) - 1; done < len(actions) {
			id := models.ToolCallID(fmt.Sprintf("%s%d", actions[done], done))
			return testkit.ToolCalls(route(t, id, contract.ToolControl, contract.ControlArgs{SessionID: helper, Action: actions[done]})), nil
		}
		return testkit.Text("led"), nil
	}, nil)
	lead := r.create(t.TempDir()).ID
	r.completes(lead, contract.Prompt{Text: "lead"}, 1)
	for call, want := range map[models.ToolCallID]struct {
		status models.ToolResultStatus
		text   string
	}{
		"pause0":  {models.ToolResultStatusOK, "Pausing"},
		"detach1": {models.ToolResultStatusFailed, "paused"},
		"resume2": {models.ToolResultStatusOK, "goes on"},
		"detach3": {models.ToolResultStatusOK, "independent"},
	} {
		if res, text := r.findToolResult(lead, call); res == nil || res.Status != want.status || !strings.Contains(text, want.text) {
			t.Errorf("%s = %+v %q, want %s with %q", call, res, text, want.status, want.text)
		}
	}
	spawned, _ := r.findToolResult(lead, "spawn")
	helper := spawned.Metadata[contract.MetaSessionID]
	if info := r.session(helper); info.SpawnMode != contract.SpawnModeDetach || !info.Running || info.Pause != "" {
		t.Errorf("the detached helper = %+v", info)
	}
	close(release)
	testkit.Eventually(t, "the helper", func() bool { return r.runsEnded(helper, core.RunStatusCompleted) == 1 && !r.h.isAdmitted(helper) })
	if got := r.runsEnded(lead, core.RunStatusCompleted); got != 1 {
		t.Errorf("the lead took %d Runs, want it not woken", got)
	}
}

// Only the Session that spawned a helper controls it, as the store has it now.
func TestOnlyItsParentControlsAHelper(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	main, stranger := p.start("work main"), p.start("work stranger")
	near := p.helper(main, contract.SpawnModeNotify, "work near")
	peer := p.helper(main, contract.SpawnModeNotify, "work peer")
	free := p.helper(main, contract.SpawnModeDetach, "work free")
	for _, name := range []string{"near", "peer", "free"} {
		p.calling(name)
	}
	const why = "is not a wait or notify helper of"
	for name, pair := range map[string][2]string{
		"a stranger": {stranger, near}, "a peer": {peer, near}, "the helper": {near, main},
		"a detached Session's parent": {main, free}, "itself": {main, main},
	} {
		t.Run(name, func(t *testing.T) { p.refusesControl(t, pair[0], pair[1], why, everyAction()...) })
	}
	p.refusesControl(t, main, near, "action", "", "stop")
	if res, text := p.control(main, "nobody", contract.ControlPause); res.Status != models.ToolResultStatusFailed || !strings.Contains(text, "nobody") {
		t.Errorf("pause of an unknown Session = %+v", res)
	}
	// Another Daemon detached it since this one read it.
	if err := p.h.runner.SetMetadata(t.Context(), near, map[string]string{contract.SessionSpawnMode: contract.SpawnModeDetach}); err != nil {
		t.Fatal(err)
	}
	if res, text := p.control(main, near, contract.ControlTerminate); res.Status != models.ToolResultStatusFailed || !strings.Contains(text, why) {
		t.Errorf("terminate on a stale cache = %+v", res)
	}
}

// What a person paused, on the helper or on its parent, no Agent changes. The
// Agent's own pause is another one: each is lifted by who made it.
func TestAnAgentDoesNotOverrideAPersonsPause(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	main := p.start("work main")
	near := p.helper(main, contract.SpawnModeNotify, "work near")
	p.calling("near")
	p.pause(near)
	p.open("near")
	p.parks(near)
	p.refusesControl(t, main, near, "the user paused it", contract.ControlResume, contract.ControlTerminate, contract.ControlDetach)

	p.controls(main, near, contract.ControlPause)
	if text := p.controls(main, near, contract.ControlResume); !strings.Contains(text, "until the user resumes it") {
		t.Errorf("resume under a person's pause = %q", text)
	}
	p.shows(near, contract.PausePaused)
	p.controls(main, near, contract.ControlPause)
	p.resume(near)
	p.shows(near, contract.PausePaused)
	p.pause(main)
	p.refusesControl(t, main, near, "the user paused it", contract.ControlTerminate, contract.ControlDetach)
	p.resume(main)
	p.shows(near, contract.PausePaused)
	p.controls(main, near, contract.ControlResume)
	p.done(near, 1)
}

// A terminated helper keeps its Session and history: the message that waited
// did not wake it, whoever waits for its reply is let go, and a later message
// starts it again.
func TestATerminatedHelperCanBeWokenAgain(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	main := p.start("work main")
	near := p.helper(main, contract.SpawnModeNotify, "work near")
	p.calling("near")
	p.controls(main, near, contract.ControlPause)
	p.open("near")
	p.parks(near)
	send := func(args contract.SendArgs) models.ToolResult {
		args.To = near
		res, err := p.h.runSend(t.Context(), models.ToolUse{SessionID: models.SessionID(main), Arguments: sendCallJSON(t, args)}, nil)
		if err != nil {
			t.Errorf("send: %v", err)
		}
		return res
	}
	if res := send(contract.SendArgs{Message: "queued"}); res.Status != models.ToolResultStatusOK {
		t.Fatalf("send = %+v", res)
	}
	peeked, err := p.h.runPeek(t.Context(), models.ToolUse{SessionID: models.SessionID(main), Arguments: json.RawMessage(`{"session_id":"` + near + `"}`)}, nil)
	if err != nil || peeked.Status != models.ToolResultStatusOK {
		t.Errorf("peek at a paused Session = %+v, %v", peeked, err)
	}
	p.shows(near, contract.PausePaused)
	// Opened here and not by a send, whose message could arrive after the terminate and rightly wake the helper.
	wait, ok := p.h.waits.begin(main, near)
	if !ok {
		t.Fatal("no wait for the helper")
	}

	p.controls(main, near, contract.ControlTerminate)
	select {
	case outcome := <-wait.settled:
		if !strings.Contains(outcome.missing, "terminated") {
			t.Errorf("the waiting send was told %+v", outcome)
		}
	default:
		t.Error("a send still waits for a terminated Session")
	}
	testkit.Eventually(t, "the end of the Run", func() bool { return p.runsEnded(near, core.RunStatusCanceled) == 1 && !p.h.isAdmitted(near) })
	if p.metadata(near)[contract.SessionHumanStopped] != "" || p.act.Calls() != 0 {
		t.Errorf("metadata = %v after %d tool calls, want no person's stop and no call", p.metadata(near), p.act.Calls())
	}
	if res, text := p.control(main, near, contract.ControlTerminate); res.Status != models.ToolResultStatusFailed {
		t.Errorf("terminate of an idle helper = %q", text)
	}
	if res := send(contract.SendArgs{Message: "again"}); res.Status != models.ToolResultStatusOK {
		t.Fatalf("send = %+v", res)
	}
	p.done(near, 1)
	if told := p.told(near); !slices.ContainsFunc(told, func(text string) bool { return strings.HasSuffix(text, "work near") }) {
		t.Errorf("the history is gone: %q", told)
	}
}

// An Agent's pause is over with its own work, so its helper is not left paused
// with no Agent to resume it.
func TestAnAgentsPauseEndsWithItsWork(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	main := p.start("answer main")
	near := p.helper(main, contract.SpawnModeNotify, "work near")
	p.calling("near")
	p.controls(main, near, contract.ControlPause)
	p.open("near")
	p.parks(near)
	p.open("main")
	p.done(near, 1)
	testkit.Eventually(t, "the report", func() bool { return p.session(main).Helpers == 0 && !p.h.isAdmitted(main) })
}

// An Agent does not pause the helper that its own spawn call waits for, since
// it could then never resume it.
func TestAnAgentDoesNotPauseWhatItWaitsFor(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	main := p.create(t.TempDir()).ID
	p.prompted(main, "inline work near")
	p.calling("near")
	near := p.helpersOf(main)[0].ID
	p.refusesControl(t, main, near, "still waits for it", contract.ControlPause, contract.ControlDetach)
	p.open("near")
	p.done(main, 1)
}

// A person who turned subagents off for a Session gets no control tool in it.
func TestControlIsOffWithSubagents(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("ok"), testkit.Text("ok"))
	r := newRig(t, model, nil)
	for _, off := range []bool{false, true} {
		var info contract.SessionInfo
		if status := r.do(http.MethodPost, contract.RouteSessions, contract.NewSession{NoSubagents: off}, &info); status != http.StatusCreated {
			t.Fatalf("create = %d", status)
		}
		r.completes(info.ID, contract.Prompt{Text: "hello"}, 1)
		request, _ := model.LastRequest()
		if defined := offertest.Told(request)[contract.ToolControl] != ""; defined == off {
			t.Errorf("subagents off %v: the model is told of control: %v", off, defined)
		}
		if declared := toolNames(request.Tools); slices.Contains(declared, contract.ToolControl) {
			t.Errorf("subagents off %v: the request declares %q, want control behind call", off, declared)
		}
		call := controlCall(t, "c", "other", contract.ControlPause)
		res, err := r.h.runControl(t.Context(), models.ToolUse{SessionID: models.SessionID(info.ID), Arguments: call.Arguments}, nil)
		if refused := strings.Contains(res.SafeError, "disabled"); err != nil || refused != off {
			t.Errorf("subagents off %v: control = %+v, %v", off, res, err)
		}
	}
}
