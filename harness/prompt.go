package harness

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// titleRunes is the most characters of a prompt a title takes.
const titleRunes = 60

// errNotRun stands for a refusal the Runner gave without an error.
var errNotRun = models.ErrorOf(models.CodeInternalInvariant, "harness: the run was not admitted")

type attachMode uint8

const (
	attachFromPrompt attachMode = iota
	attachAlreadyDone
)

// runOutcome is the settled outcome of one launched Run.
type runOutcome struct {
	response host.RunResponse
	err      error
}

// launchHandle tracks one admitted Run's completion and RunID.
type launchHandle struct {
	done  <-chan runOutcome
	runID func() models.RunID
}

// prompt answers POST RoutePrompt.
func (h *Harness) prompt(w http.ResponseWriter, r *http.Request) {
	var request contract.Prompt
	if !decodeMessage(w, r, &request) {
		return
	}
	id := r.PathValue("id")
	h.clearHumanTurnState(r.Context(), id)
	if err := h.startRun(r.Context(), id, request); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, struct{}{})
}

// startRun starts a Run of the Session in a goroutine of the Harness and
// returns once it is admitted, or with the refusal.
func (h *Harness) startRun(ctx context.Context, id string, p contract.Prompt) error {
	return h.startRunWith(ctx, id, p, attachFromPrompt)
}

func (h *Harness) startRunWith(ctx context.Context, id string, p contract.Prompt, mode attachMode) error {
	_, err := h.startRunTracked(ctx, id, p, mode, nil)
	return err
}

// startRunHandle starts a Run and returns a launchHandle carrying its final
// outcome and RunID; onEvent receives live Events from StreamRunAdmitted.
func (h *Harness) startRunHandle(ctx context.Context, id string, p contract.Prompt, onEvent func(core.Event)) (*launchHandle, error) {
	return h.startRunTracked(ctx, id, p, attachFromPrompt, onEvent)
}

func (h *Harness) startRunTracked(ctx context.Context, id string, p contract.Prompt, mode attachMode, onEvent func(core.Event)) (*launchHandle, error) {
	if h.isDraining() {
		return nil, host.ErrDraining
	}
	// The MCP servers are pinned before the Run starts so none it may use closes under it.
	tools, hold := h.pinMCP()
	run, err := h.plan(ctx, id, p, mode)
	if err != nil {
		hold()
		return nil, err
	}
	if err := h.reserveOrWait(ctx, id); err != nil {
		hold()
		return nil, err
	}
	unlockScope, err := h.lockSessionScope(id)
	if err != nil {
		hold()
		h.unreserve(id)
		return nil, err
	}
	release, err := h.prepareRunResources(ctx, id, &run, tools, hold)
	if err != nil {
		unlockScope()
		return nil, err
	}
	if run.rememberSlash {
		run.prompt.Text = formatRememberPrompt(run.rememberNote, run.facts.workspace)
	}
	versions, err := h.noteBefore(ctx, id, run, tools.versions)
	if err != nil {
		unlockScope()
		release()
		h.unreserve(id)
		return nil, err
	}
	update := h.runUpdate(id, run, versions)
	request := host.RunRequest{SessionID: id, RequestID: p.RequestID, Agent: run.agent, Prompt: run.prompt.Text, Update: update}
	handle, err := h.launchWith(request, release, unlockScope, onEvent)
	if err != nil {
		return nil, err
	}
	h.admitted(id, run.model, run.effort, update)
	return handle, nil
}

// prepareRunResources verifies the Session was not deleted or replaced between
// plan and reservation, reloads the authoritative workspace under the scope
// lock so sandbox tools and registry snapshots share one Run scope, runs
// caller admission control before workspace pinning or Record mutations, and
// returns the combined release callback on success.
func (h *Harness) prepareRunResources(ctx context.Context, id string, run *plannedRun, tools mcpTools, hold func()) (func(), error) {
	ws, err := h.verifyRunSession(ctx, id, run.facts.epoch)
	if err != nil {
		hold()
		h.unreserve(id)
		return nil, err
	}
	run.facts.workspace = ws
	h.setRunWorkspace(id, ws)
	admitRelease, err := h.admit.admit(ctx, h.runner, id, run.agent)
	if err != nil {
		hold()
		h.unreserve(id)
		return nil, err
	}
	pinned, err := h.pin(id, ws)
	if err != nil {
		admitRelease()
		hold()
		h.unreserve(id)
		return nil, err
	}
	clearMCP := h.setMCPPin(id, tools)
	return func() {
		clearMCP()
		pinned()
		hold()
		admitRelease()
	}, nil
}

// verifyRunSession checks under sessionLife that id still exists with the same
// Record epoch seen during plan and returns its authoritative workspace so a
// concurrent scope assignment never splits instructions from sandbox paths.
func (h *Harness) verifyRunSession(ctx context.Context, id, wantEpoch string) (string, error) {
	unlock := h.sessionLife.lock(id)
	defer unlock()
	rec, err := h.openRecord(ctx, id)
	if err != nil {
		return "", err
	}
	if wantEpoch != "" && rec.RecordEpoch() != wantEpoch {
		return "", &models.RuntimeError{
			Code:      models.CodeInvalidState,
			Message:   "harness: session was replaced before run admission",
			NotRun:    true,
			Retryable: true,
		}
	}
	return rec.Info().Metadata[contract.SessionWorkspace], nil
}

func (h *Harness) runUpdate(id string, run plannedRun, versions string) map[string]string {
	update := h.titleUpdate(id, run.prompt.Text)
	if versions != "" {
		update[contract.SessionVersions] = versions
	}
	if run.facts.forked {
		update[contract.SessionForked] = ""
	}
	return update
}

// plannedRun is what a Run is started with: the facts of its Session, the
// prompt with the lines of its files, and the model with its Agent.
type plannedRun struct {
	facts                facts
	prompt               contract.Prompt
	model, effort, agent string
	rememberSlash        bool
	rememberNote         string
}

// plan reads what a Run of p needs, or refuses it. It reserves nothing.
func (h *Harness) plan(ctx context.Context, id string, p contract.Prompt, mode attachMode) (plannedRun, error) {
	if strings.TrimSpace(p.Text) == "" {
		return plannedRun{}, models.ErrorOf(models.CodeInvalidArgument, "harness: the prompt is blank")
	}
	remNote, remSlash := parseRememberSlash(p.Text)
	if remSlash && !h.rememberEnabled() {
		return plannedRun{}, models.ErrorOf(models.CodeInvalidArgument, "harness: /remember is disabled; enable experimental.remember first")
	}
	setup := h.setup()
	if !h.keySet(setup) {
		return plannedRun{}, errNoKey
	}
	h.settle(ctx, id)
	f, err := h.reread(ctx, id)
	if err != nil {
		return plannedRun{}, err
	}
	model, effort, err := h.choose(setup, f, p)
	if err != nil {
		return plannedRun{}, err
	}
	agent, err := h.ensureProfile(model, effort)
	if err != nil {
		return plannedRun{}, err
	}
	if mode == attachFromPrompt {
		if p.Text, err = h.attach(ctx, id, f, p.Text, p.Attachments); err != nil {
			return plannedRun{}, err
		}
	}
	return plannedRun{
		facts:         f,
		prompt:        p,
		model:         model,
		effort:        effort,
		agent:         agent,
		rememberSlash: remSlash,
		rememberNote:  remNote,
	}, nil
}

// launch runs request in a goroutine under the Harness's context and waits for
// its admission.
func (h *Harness) launch(request host.RunRequest, release func()) error {
	_, err := h.launchWith(request, release, nil, nil)
	return err
}

// launchWith runs request in a goroutine under the Harness's context, which no
// request cancels, and waits for its admission. The Run counts as ended at its
// run_ended, while the admission stays held until the Runner releases it after
// any follow-on Runs settle. unlockScope is released as soon as the Runner
// claims the Session or refuses admission.
func (h *Harness) launchWith(request host.RunRequest, release, unlockScope func(), onEvent func(core.Event)) (*launchHandle, error) {
	h.markLaunched(request.SessionID)
	finish := sync.OnceFunc(func() {
		if release != nil {
			release()
		}
		h.clearAdmission(request.SessionID)
		h.runs.Done()
	})
	task := &launchTask{
		h:           h,
		request:     request,
		lease:       &runLease{release: finish, pin: h.mcpPin(request.SessionID)},
		unlockScope: unlockScope,
		onEvent:     onEvent,
		admitted:    make(chan struct{}),
		refused:     make(chan error, 1),
		done:        make(chan runOutcome, 1),
	}
	h.runs.Go(task.run)
	select {
	case <-task.admitted:
		return &launchHandle{done: task.done, runID: task.runID}, nil
	case err := <-task.refused:
		return nil, err
	}
}

type launchTask struct {
	h           *Harness
	request     host.RunRequest
	lease       *runLease
	unlockScope func()
	onEvent     func(core.Event)
	admitted    chan struct{}
	refused     chan error
	done        chan runOutcome
	once        sync.Once
	started     atomic.Value
}

func (l *launchTask) runID() models.RunID {
	id, _ := l.started.Load().(models.RunID)
	return id
}

func (l *launchTask) end(run models.RunID) {
	l.once.Do(func() { l.h.runEnded(l.request.SessionID, run) })
}

func (l *launchTask) handleEvent(event core.Event) error {
	switch e := event.(type) {
	case core.RunStarted:
		l.started.Store(e.RunID)
		l.h.runStarted(l.request.SessionID, e.RunID)
	case core.RunEnded:
		l.end(e.RunID)
	}
	if l.onEvent != nil {
		l.onEvent(event)
	}
	return nil
}

func (l *launchTask) run() {
	defer close(l.done)
	defer func() {
		if l.unlockScope != nil {
			l.unlockScope()
		}
		// [LIVENESS] a refusal before admission leaves the launch responsible for releasing pins and admission state.
		if rel, ok := l.lease.take(); ok {
			rel()
		}
	}()
	runCtx := context.WithValue(l.h.ctx, runLeaseKey{}, l.lease)
	called := false
	resp, err := l.h.runner.StreamRunAdmitted(runCtx, l.request, func() {
		called = true
		if l.unlockScope != nil {
			l.unlockScope()
		}
		close(l.admitted)
	}, l.handleEvent)
	if called {
		l.h.storeTitle(l.request.SessionID)
		l.done <- runOutcome{response: resp, err: err}
	}
	l.end(l.runID())
	if !called {
		l.refused <- orDefaultError(err, errNotRun)
	}
}

// orDefaultError is err, or fallback when err is nil.
func orDefaultError(err, fallback error) error {
	if err == nil {
		return fallback
	}
	return err
}

// pin calls Config.Pin, and returns a release to call once.
func (h *Harness) pin(id, workspace string) (func(), error) {
	if h.cfg.Pin == nil {
		return func() {}, nil
	}
	release, err := h.cfg.Pin(models.SessionID(id), workspace)
	if err != nil {
		return nil, err
	}
	if release == nil {
		return func() {}, nil
	}
	return release, nil
}

// titleUpdate is the title a Run writes into the metadata first: the one the
// Agent reported, or the first line of the first prompt when the Session has
// none. It is empty, and never nil, when there is none to write.
func (h *Harness) titleUpdate(id, text string) map[string]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := map[string]string{}
	f := h.sessions[id]
	if f == nil {
		return out
	}
	switch {
	case f.reported != "" && f.reported != f.title:
		out = f.titleMetadata(f.reported)
	case f.title == "" && f.reported == "":
		out[contract.SessionTitle] = firstLine(text)
	}
	if f.frozenMCPDirty {
		out[contract.SessionMCPTools] = marshalFrozenMCP(f.frozenMCP)
	}
	if f.rememberDirty && f.rememberFrozen != "" {
		out[contract.SessionRememberTool] = f.rememberFrozen
	}
	return out
}

// titleMore follows a first title that left part of its line out.
const titleMore = "…"

// firstLine is the first line of a message that holds anything, cut between
// two words to fit titleRunes, or at titleRunes when no space fits, with
// titleMore after it when anything was left out. A file is named in it
// as a person reads its mark, such as "Image 1".
func firstLine(message string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(contract.PlainMarks(contract.SplitAttachments(message))), "\n")
	line = strings.TrimSpace(line)
	runes := []rune(line)
	if len(runes) <= titleRunes {
		return line
	}
	kept := string(runes[:titleRunes])
	if unicode.IsSpace(runes[titleRunes]) {
		return kept + titleMore
	}
	if i := strings.LastIndexFunc(kept, unicode.IsSpace); i > 0 {
		kept = strings.TrimRightFunc(kept[:i], unicode.IsSpace)
	}
	return kept + titleMore
}

// admitted remembers what an admitted Run changed, and tells the Clients.
func (h *Harness) admitted(id, model, effort string, update map[string]string) {
	h.mu.Lock()
	if f := h.sessions[id]; f != nil {
		applyAdmittedUpdate(f, model, effort, update)
	}
	h.mu.Unlock()
	h.hub.send(contract.NoticeSessions)
}

func applyAdmittedUpdate(f *facts, model, effort string, update map[string]string) {
	f.model, f.effort, f.ran, f.forked = model, effort, true, false
	if versions, ok := update[contract.SessionVersions]; ok {
		f.versions = versions
	}
	if raw, ok := update[contract.SessionMCPTools]; ok && marshalFrozenMCP(f.frozenMCP) == raw {
		f.frozenMCPDirty = false
		f.mcpInStore = true
		f.rawMCP = raw
	}
	if raw, ok := update[contract.SessionRememberTool]; ok && f.rememberFrozen == raw {
		f.rememberDirty = false
		f.rawRemember = raw
	}
	if title, ok := update[contract.SessionTitle]; ok {
		f.title = title
		if f.reported == title {
			f.reported = ""
		}
	}
}
