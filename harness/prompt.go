package harness

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// prompt answers POST RoutePrompt.
func (h *Harness) prompt(w http.ResponseWriter, r *http.Request) {
	var request contract.Prompt
	if !decodeMessage(w, r, &request) {
		return
	}
	id := r.PathValue("id")
	h.personWrote(r.Context(), id)
	if _, err := h.startRun(r.Context(), id, askedByPerson, request, nil); err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusAccepted, struct{}{})
}

// asker is who a Run is started for.
type asker int

const (
	// askedByAgent is another Session, by a spawn, a message or a report, or a
	// schedule.
	askedByAgent asker = iota
	askedByPerson
)

// startRun starts a Run of the Session for by in a goroutine of the Harness, and
// returns once it is admitted, or with the refusal, which says NotRun. onEvent
// is given each of its Events, unless it is nil.
func (h *Harness) startRun(ctx context.Context, id string, by asker, p contract.Prompt, onEvent func(core.Event)) (*launchHandle, error) {
	said := spoken{Prompt: p}
	handle, err := h.startSpoken(ctx, id, by, &said, onEvent)
	h.freeLabels(id, &said, err)
	return handle, err
}

// startSpoken is startRun for a prompt whose files may be prepared already. On
// a refusal they are the caller's still, to say again or to take back.
func (h *Harness) startSpoken(ctx context.Context, id string, by asker, p *spoken, onEvent func(core.Event)) (*launchHandle, error) {
	if h.isDraining() {
		return nil, host.ErrDraining
	}
	run, err := h.plan(ctx, id, p)
	if err == nil {
		run.by = by
		err = h.reserveOrWait(ctx, id)
	}
	if err != nil {
		return nil, notRun(err)
	}
	ctx, done := h.sessions.startUnder(ctx, id)
	defer done()
	handle, err := h.startReserved(ctx, id, run, onEvent)
	if err == nil {
		return handle, nil
	}
	if stopped, ok := errors.AsType[*models.RuntimeError](context.Cause(ctx)); ok {
		// The step that the stop cut short knows only that its ctx ended.
		err = stopped
	}
	// [CONTRACT] nothing ran, whichever step refused it, and a Client sends the text again by that alone.
	return nil, notRun(err)
}

// startReserved starts run, for which the Session is reserved, or gives the
// reservation back and says why not. ctx is that of startUnder.
func (h *Harness) startReserved(ctx context.Context, id string, run plannedRun, onEvent func(core.Event)) (*launchHandle, error) {
	var held runResources
	defer func() {
		// [LIVENESS] every way out before launch owns the Run gives the reservation back here, last, or the Session would stay busy for good.
		if held.rollback() {
			h.unreserve(id)
		}
	}()
	unlockScope, err := h.lockScopeForRun(ctx, id)
	if err != nil {
		return nil, err
	}
	held.add(unlockScope)
	if run, err = h.refreshPlan(ctx, id, run); err != nil {
		return nil, err
	}
	release, err := h.pinRun(ctx, id, run)
	if err != nil {
		return nil, err
	}
	// [CONCURRENCY] hold cross-Daemon scope ownership for the full runLease lifetime (including queued follow-ons).
	held.add(func() { h.clearStoreScopeLease(id) })
	held.add(release)
	if run.rememberSlash {
		text, attached := contract.SplitAttachments(run.prompt.Text)
		run.prompt.Text = contract.JoinAttachments(rememberMessage(text, run.rememberNote, run.facts.workspace), attached)
	}
	versions, err := h.noteBefore(ctx, id, run)
	if err != nil {
		return nil, err
	}
	// The facts were read before noteBefore, so a Segment that closed since, as when a compaction in the background ends now, is the Run's to tell of.
	h.tellSegment(id, run.facts.segment)
	update := h.runUpdate(id, run, versions)
	request := host.RunRequest{SessionID: id, RequestID: run.prompt.RequestID, Agent: run.agent, Prompt: run.prompt.Text, Update: update}
	handle, err := h.launch(request, held.handOver(), onEvent)
	if err != nil {
		return nil, err
	}
	h.admitted(id, run, update)
	return handle, nil
}

// refreshPlan returns run as it is once the scope of its Session is held: by the
// facts as they are now, with the model they name, unless the Session was deleted
// or replaced since plan, or a person stopped it and did not ask for the Run.
func (h *Harness) refreshPlan(ctx context.Context, id string, run plannedRun) (plannedRun, error) {
	fresh, err := h.verifyRunSession(ctx, id, run.facts.epoch)
	if err != nil {
		return plannedRun{}, err
	}
	// [CONTRACT] a stop may have come since the Agent was found free to start the Session, and only its person takes it back.
	if fresh.humanStopped && run.by != askedByPerson {
		return plannedRun{}, errStoppedByUser
	}
	if fresh.model != run.facts.model || fresh.effort != run.facts.effort {
		if err := h.chooseModel(h.setup(), &run, fresh); err != nil {
			return plannedRun{}, err
		}
	}
	run.facts = fresh
	return run, nil
}

// pinRun pins what the Run about to start works with, and returns what lets go of
// all of it. On failure it holds nothing.
func (h *Harness) pinRun(ctx context.Context, id string, run plannedRun) (release func(), err error) {
	h.setRunWorkspace(id, run.facts.workspace)
	// [DATA-LOSS] a /remember that this Run cannot carry out is refused before noteBefore takes the Session back.
	if on := h.pinRemember(id); run.rememberSlash && !on {
		return nil, errRememberDisabled
	}
	var pins runResources
	defer pins.rollback()
	admitRelease, err := h.admit.admit(ctx, h.runner, id, run.agent)
	if err != nil {
		return nil, err
	}
	pins.add(admitRelease)
	_, unpin, err := h.registry.Pin(models.SessionID(id), run.facts.workspace)
	if err != nil {
		return nil, err
	}
	pins.add(unpin)
	// The MCP servers are pinned last, so a refused Run reads no MCP file, and before the Run starts, so none it may use closes under it.
	pins.add(h.pinMCP(id))
	return pins.handOver(), nil
}

// chooseModel gives run the model and the effort that its prompt names, that f
// has, or that s has by default, and registers their Agent.
func (h *Harness) chooseModel(s setup, run *plannedRun, f facts) error {
	model, effort, err := h.choose(s, f, run.prompt)
	if err != nil {
		return err
	}
	agent, err := h.ensureProfile(model, effort)
	if err != nil {
		return err
	}
	run.model, run.effort, run.agent = model, effort, agent
	return nil
}

// verifyRunSession checks under sessionLife that id still exists with the same
// Record epoch seen during plan and refreshes all authoritative Session facts
// (workspace, versions, model) from the Store under the scope lock.
func (h *Harness) verifyRunSession(ctx context.Context, id, wantEpoch string) (facts, error) {
	unlock := h.sessionLife.Lock(id)
	defer unlock()
	f, err := h.readFacts(ctx, id)
	if err != nil {
		return facts{}, err
	}
	if wantEpoch != "" && f.epoch != wantEpoch {
		return facts{}, &models.RuntimeError{
			Code:      models.CodeInvalidState,
			Message:   "harness: session was replaced before run admission",
			NotRun:    true,
			Retryable: true,
		}
	}
	return f, nil
}

func (h *Harness) runUpdate(id string, run plannedRun, versions string) map[string]string {
	update := h.titleUpdate(id, run.prompt.Text)
	if versions != "" {
		update[contract.SessionVersions] = versions
	}
	if run.facts.forked {
		update[contract.SessionForked] = ""
	}
	if run.facts.humanStopped {
		// [CONCURRENCY] only the person's Run gets here, and the Session is stopped until that holds it: a report would otherwise start one first, and the person be told that it is busy.
		update[contract.SessionHumanStopped] = ""
	}
	if h.usesStoreScopeLease() {
		update[scopeLeaseKey] = h.runner.Instance()
	}
	return update
}

// plannedRun is what a Run is started with: the facts of its Session, the
// prompt with the lines of its files, and the model with its Agent.
type plannedRun struct {
	by                   asker
	facts                facts
	prompt               contract.Prompt
	model, effort, agent string
	rememberSlash        bool
	rememberNote         string
}

// plan reads what a Run of p needs, or refuses it. It reserves nothing, and
// prepares the files of p last, so one that is refused for its model keeps
// none.
func (h *Harness) plan(ctx context.Context, id string, p *spoken) (plannedRun, error) {
	if strings.TrimSpace(p.Text) == "" {
		return plannedRun{}, models.ErrorOf(models.CodeInvalidArgument, "harness: the prompt is blank")
	}
	rawText, _ := contract.SplitAttachments(p.Text)
	note, remember := parseRememberSlash(rawText)
	if remember && !h.rememberEnabled() {
		return plannedRun{}, errRememberDisabled
	}
	setup := h.setup()
	h.seeCatalog(setup)
	h.settle(ctx, id)
	f, err := h.readFacts(ctx, id)
	if err != nil {
		return plannedRun{}, err
	}
	run := plannedRun{facts: f, prompt: p.Prompt, rememberSlash: remember, rememberNote: note}
	if err := h.chooseModel(setup, &run, f); err != nil {
		return plannedRun{}, err
	}
	if err := h.prepare(ctx, id, p); err != nil {
		return plannedRun{}, err
	}
	run.prompt.Text = p.files.join(p.Text)
	return run, nil
}
