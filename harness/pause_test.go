package harness

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// pauseRig is a rig whose Sessions do the task on the last line they were sent,
// asked for through the Go client. "work NAME" waits in its model call until
// open(NAME), calls act and ends; "answer NAME" waits so and ends, and "break
// NAME" fails; "inline TASK" spawns a helper for TASK and waits for it. Anything
// else ends at once.
type pauseRig struct {
	*rig

	client *client.Client
	act    *testkit.FakeTool

	mu    sync.Mutex
	gates map[string]chan struct{}
	calls map[string]int
}

func newPauseRig(t *testing.T, edits ...func(*testConfig)) *pauseRig {
	t.Helper()
	p := &pauseRig{act: testkit.NewFakeTool("act", "acted"), gates: map[string]chan struct{}{}, calls: map[string]int{}}
	p.rig, _ = newFuncRig(t, p.reply, func(c *testConfig) {
		c.Tools = []models.Tool{p.act}
		for _, edit := range edits {
			edit(c)
		}
	})
	p.client = client.New(client.Config{BaseURL: p.server.URL})
	return p
}

func (p *pauseRig) reply(ctx context.Context, req models.ModelRequest) (testkit.Script, error) {
	user := lastUserText(req)
	verb, rest, _ := strings.Cut(user[strings.LastIndex(user, "\n")+1:], " ")
	if lastIsToolResult(req) || !slices.Contains([]string{"work", "answer", "break", "inline"}, verb) {
		return testkit.Text("did it"), nil
	}
	if verb == "inline" {
		return testkit.ToolCalls(spawnOf(p.t, "inline", contract.SpawnArgs{Prompt: rest})), nil
	}
	p.mu.Lock()
	p.calls[rest]++
	p.mu.Unlock()
	select {
	case <-p.gate(rest):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	switch verb {
	case "answer":
		return testkit.Text("did it"), nil
	case "break":
		return nil, errors.New("the provider is down")
	}
	return testkit.ToolCalls(models.ToolCall{ID: "act", ToolID: "act", Arguments: json.RawMessage(`{}`)}), nil
}

func (p *pauseRig) gate(name string) chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.gates[name] == nil {
		p.gates[name] = make(chan struct{})
	}
	return p.gates[name]
}

func (p *pauseRig) open(name string) { close(p.gate(name)) }

func (p *pauseRig) callsOf(name string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls[name]
}

// calling waits until the model works on the task name.
func (p *pauseRig) calling(name string) {
	p.t.Helper()
	testkit.Eventually(p.t, "the model call of "+name, func() bool { return p.callsOf(name) == 1 })
}

// start begins the task "VERB NAME" in a new Session, and waits for its model call.
func (p *pauseRig) start(task string) string {
	p.t.Helper()
	id := p.create(p.t.TempDir()).ID
	p.prompted(id, task)
	_, name, _ := strings.Cut(task, " ")
	p.calling(name)
	return id
}

func (p *pauseRig) prompted(id, task string) {
	p.t.Helper()
	if err := p.client.Prompt(p.t.Context(), id, contract.Prompt{Text: task}); err != nil {
		p.t.Fatalf("prompt %q: %v", task, err)
	}
}

// helper plays a spawn call of parent, in mode, and returns the Session it started.
func (p *pauseRig) helper(parent, mode, task string) string {
	p.t.Helper()
	res, err := p.h.runSpawn(p.t.Context(), models.ToolUse{SessionID: models.SessionID(parent), Arguments: spawnCallJSON(p.t, contract.SpawnArgs{Prompt: task, Mode: mode})}, nil)
	if err != nil || res.Status != models.ToolResultStatusOK {
		p.t.Fatalf("spawn = %+v, %v", res, err)
	}
	return res.Metadata[contract.MetaSessionID]
}

func (p *pauseRig) pause(id string) {
	p.t.Helper()
	if err := p.client.Pause(p.t.Context(), id); err != nil {
		p.t.Fatalf("pause: %v", err)
	}
}

func (p *pauseRig) resume(id string) {
	p.t.Helper()
	if err := p.client.Resume(p.t.Context(), id); err != nil {
		p.t.Fatalf("resume: %v", err)
	}
}

// shows fails the test unless the Session is shown at work, and paused as want says.
func (p *pauseRig) shows(id, want string) {
	p.t.Helper()
	info, err := p.client.Session(p.t.Context(), id)
	if err != nil || !info.Running || info.Pause != want {
		p.t.Fatalf("session %s: running %v, pause %q, %v; want it running with pause %q", id, info.Running, info.Pause, err, want)
	}
}

// parks waits until the Session is shown as paused.
func (p *pauseRig) parks(id string) {
	p.t.Helper()
	testkit.Eventually(p.t, "the Run to wait", func() bool {
		info, err := p.client.Session(p.t.Context(), id)
		return err == nil && info.Running && info.Pause == contract.PausePaused
	})
}

// done waits until the Session has completed n Runs and is idle.
func (p *pauseRig) done(id string, n int) {
	p.t.Helper()
	testkit.Eventually(p.t, "the completed Run", func() bool { return p.runsEnded(id, core.RunStatusCompleted) == n && !p.h.isAdmitted(id) })
}

// runsOf lists the Runs of a Session.
func (p *pauseRig) runsOf(id string) (runs []models.RunID) {
	p.t.Helper()
	for _, event := range p.storedOf(id) {
		if e, ok := event.(core.RunStarted); ok {
			runs = append(runs, e.RunID)
		}
	}
	return runs
}

// told lists the messages the Session was sent, notices included.
func (p *pauseRig) told(id string) (texts []string) {
	p.t.Helper()
	for _, event := range p.storedOf(id) {
		if e, ok := event.(core.MessageCommitted); ok {
			texts = append(texts, models.TextOf(e.Message))
		}
	}
	return texts
}

// A paused Run finishes its model call and then waits, still running and with
// a message queued, until it is resumed: the same Run goes on, told nothing.
func TestAPausedRunGoesOnWhereItWaited(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	id := p.start("work main")
	before := p.told(id)
	p.pause(id)
	p.shows(id, contract.PausePausing)
	p.open("main")
	p.parks(id)
	if listed := p.session(id); listed.Pause != contract.PausePaused || !listed.Running {
		t.Errorf("listed with pause %q, running %v", listed.Pause, listed.Running)
	}
	if sent, err := p.client.Send(t.Context(), id, contract.Message{Text: "and this"}); err != nil || !sent.Queued {
		t.Errorf("message = %+v, %v; want it queued", sent, err)
	}
	p.pause(id)
	p.shows(id, contract.PausePaused)
	if p.act.Calls() != 0 {
		t.Error("a paused Run ran its tool")
	}

	p.resume(id)
	p.done(id, 1)
	if runs := p.runsOf(id); len(runs) != 1 || p.act.Calls() != 1 {
		t.Errorf("%d Runs and %d tool calls, want one of each", len(runs), p.act.Calls())
	}
	if got, want := p.told(id), slices.Concat(before, []string{"and this"}); !slices.Equal(got, want) {
		t.Errorf("the Session was told %q, want %q", got, want)
	}
	if got := p.session(id).Pause; got != "" {
		t.Errorf("an idle Session shows pause %q", got)
	}
}

// Nothing is paused in an idle Session, and nothing stays of the request.
func TestAnIdleSessionIsNotPaused(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	id := p.create(t.TempDir()).ID
	for name, call := range map[string]func(context.Context, string) error{"pause": p.client.Pause, "resume": p.client.Resume} {
		if err := call(t.Context(), id); !client.IsCode(err, string(models.CodeInvalidState)) {
			t.Errorf("%s of an idle Session = %v, want invalid_state", name, err)
		}
		if err := call(t.Context(), "nobody"); !client.IsCode(err, string(models.CodeNotFound)) {
			t.Errorf("%s of an unknown Session = %v, want not_found", name, err)
		}
	}
	p.prompted(id, "hello")
	p.done(id, 1)
	p.prompted(id, "work main")
	p.calling("main")
	p.resume(id)
	p.shows(id, "")
}

// A pause holds the helpers the Session depends on and no detached one. The
// pause a person put on one helper alone is lifted alone.
func TestAPauseHoldsTheHelpersAndNoOthers(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	main := p.start("work main")
	near := p.helper(main, contract.SpawnModeNotify, "work near")
	apart := p.helper(main, contract.SpawnModeNotify, "work apart")
	free := p.helper(main, contract.SpawnModeDetach, "work free")
	for _, name := range []string{"near", "apart", "free"} {
		p.calling(name)
	}
	p.pause(apart)
	p.shows(main, "")
	p.shows(near, "")
	p.pause(main)
	for _, name := range []string{"main", "near", "apart", "free"} {
		p.open(name)
	}
	p.done(free, 1)
	for _, id := range []string{main, near, apart} {
		p.parks(id)
	}
	for _, helper := range p.helpersOf(main) {
		if helper.Pause != contract.PausePaused {
			t.Errorf("helper %s is listed with pause %q", helper.ID, helper.Pause)
		}
	}

	p.resume(main)
	p.done(near, 1)
	p.parks(apart)
	p.resume(apart)
	p.done(apart, 1)
	testkit.Eventually(t, "the reports", func() bool { return !p.h.isAdmitted(main) && p.session(main).Helpers == 0 })
	if got := p.runsEnded(main, core.RunStatusCanceled); got != 0 {
		t.Errorf("%d Runs were canceled", got)
	}
}

// Lifting the pause of a helper alone leaves the one its parent is under.
func TestAHelperStaysUnderThePauseOfItsParent(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	main := p.start("work main")
	near := p.helper(main, contract.SpawnModeNotify, "work near")
	p.calling("near")
	p.pause(main)
	p.pause(near)
	p.open("near")
	p.parks(near)
	p.resume(near)
	p.shows(near, contract.PausePaused)
	p.resume(main)
	p.done(near, 1)
}

// A Session that waits inside a spawn call is paused at once, with the helper
// it waits for, and goes on with the helper's reply.
func TestASessionWaitingForAHelperIsPaused(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	main := p.create(t.TempDir()).ID
	p.prompted(main, "inline work near")
	p.calling("near")
	p.pause(main)
	near := p.helpersOf(main)[0].ID
	p.open("near")
	p.parks(near)
	p.shows(main, contract.PausePausing)
	p.resume(main)
	p.done(main, 1)
	p.wantSpawnReport(main, "inline", "did it")
	if runs := p.runsOf(near); len(runs) != 1 {
		t.Errorf("the helper took %d Runs", len(runs))
	}
}

// A helper that starts while its parent is paused, new or woken by a message,
// waits before its first model call.
func TestAHelperThatStartsUnderAPauseWaits(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	main := p.start("work main")
	idle := p.helper(main, contract.SpawnModeNotify, "hello")
	p.done(idle, 1)
	peer := p.helper(main, contract.SpawnModeDetach, "hello")
	p.done(peer, 1)
	p.pause(main)

	fresh := p.helper(main, contract.SpawnModeNotify, "work fresh")
	res, err := p.h.runSend(t.Context(), models.ToolUse{SessionID: models.SessionID(peer), Arguments: sendCallJSON(t, contract.SendArgs{To: idle, Message: "work woken"})}, nil)
	if err != nil || res.Status != models.ToolResultStatusOK {
		t.Fatalf("send = %+v, %v", res, err)
	}
	p.parks(fresh)
	p.parks(idle)
	for _, name := range []string{"main", "fresh", "woken"} {
		p.open(name)
	}
	if fresh, woken := p.callsOf("fresh"), p.callsOf("woken"); fresh+woken != 0 {
		t.Errorf("model calls under the pause: %d and %d", fresh, woken)
	}
	p.resume(main)
	p.done(fresh, 1)
	p.done(idle, 2)
}

// A pause is over with the Session it was asked of: once that has answered or
// was stopped, no helper is left paused with nobody to resume it.
func TestAPauseEndsWithItsSession(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(p *pauseRig, main string){
		"answered": func(p *pauseRig, _ string) { p.open("main") },
		"stopped":  func(p *pauseRig, main string) { p.stop(main) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newPauseRig(t)
			main := p.start("answer main")
			near := p.helper(main, contract.SpawnModeNotify, "work near")
			apart := p.helper(main, contract.SpawnModeNotify, "work apart")
			p.calling("near")
			p.calling("apart")
			p.pause(apart)
			p.pause(main)
			p.open("near")
			p.open("apart")
			p.parks(near)
			p.parks(apart)
			end(p, main)
			p.done(near, 1)
			p.shows(apart, contract.PausePaused)
		})
	}
}

// A Run that broke leaves its queued message to a Run of its own, which starts
// under the pause too.
func TestTheRunThatFollowsStaysUnderThePause(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	id := p.start("break main")
	if _, err := p.client.Send(t.Context(), id, contract.Message{Text: "work next"}); err != nil {
		t.Fatal(err)
	}
	p.pause(id)
	p.open("main")
	testkit.Eventually(t, "the next Run", func() bool { return len(p.runsOf(id)) == 2 })
	p.parks(id)
	p.open("next")
	if got := p.callsOf("next"); got != 0 {
		t.Errorf("%d model calls under the pause", got)
	}
	p.resume(id)
	p.done(id, 1)
}

// A person can pause the helpers of a Session that is idle itself. It still
// takes a prompt, whose helpers are not paused, and its end lifts nothing.
func TestTheHelpersOfAnIdleSessionArePaused(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	main := p.create(t.TempDir()).ID
	near := p.helper(main, contract.SpawnModeNotify, "work near")
	p.calling("near")
	p.pause(main)
	p.open("near")
	p.parks(near)
	if info := p.session(main); info.Running || info.Pause != "" {
		t.Errorf("the idle Session shows running %v, pause %q", info.Running, info.Pause)
	}
	p.open("other")
	p.prompted(main, "inline work other")
	p.done(main, 1)
	p.shows(near, contract.PausePaused)
	p.resume(main)
	p.done(near, 1)
}

// A Client on the notices is told when a Run that was pausing has paused.
func TestAClientIsToldOnceARunIsPaused(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	id := p.start("work main")
	notices, err := p.client.Notices(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = notices.Close() })
	p.pause(id)
	p.open("main")
	patience, cancel := context.WithTimeout(t.Context(), testkit.HangLimit)
	defer cancel()
	for {
		notice, err := notices.Next(patience)
		if err != nil {
			t.Fatalf("no notice of the pause: %v", err)
		}
		if notice.Kind == contract.NoticeSessions && p.session(id).Pause == contract.PausePaused {
			return
		}
	}
}

// Closing the Daemon ends a paused Run and does not wait for its resume.
func TestAPausedRunDoesNotHoldTheDaemon(t *testing.T) {
	t.Parallel()
	p := newPauseRig(t)
	id := p.start("work main")
	p.pause(id)
	p.open("main")
	p.parks(id)
	if status := p.do(http.MethodPost, path(contract.RoutePause, id), nil, nil); status != http.StatusNoContent {
		t.Errorf("pause = %d, want 204", status)
	}
	// The rig fails the test when Close does not end in time.
}
