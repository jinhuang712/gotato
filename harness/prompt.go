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

// prompt answers POST RoutePrompt.
func (h *Harness) prompt(w http.ResponseWriter, r *http.Request) {
	var request contract.Prompt
	if !decodeMessage(w, r, &request) {
		return
	}
	if err := h.startRun(r.Context(), r.PathValue("id"), request); err != nil {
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
	if h.isDraining() {
		return host.ErrDraining
	}
	// The MCP servers are pinned before the Run starts so none it may use closes under it.
	tools, hold := h.pinMCP()
	run, err := h.plan(ctx, id, p, mode)
	if err != nil {
		hold()
		return err
	}
	if err := h.reserveOrWait(ctx, id); err != nil {
		hold()
		return err
	}
	release, err := h.prepareRunResources(ctx, id, run, tools, hold)
	if err != nil {
		return err
	}
	versions, err := h.noteBefore(ctx, id, run, tools.versions)
	if err != nil {
		release()
		h.unreserve(id)
		return err
	}
	update := h.runUpdate(id, run, versions)
	request := host.RunRequest{SessionID: id, RequestID: p.RequestID, Agent: run.agent, Prompt: run.prompt.Text, Update: update}
	if err := h.launch(request, release); err != nil {
		return err
	}
	h.admitted(id, run.model, run.effort, update)
	return nil
}

// prepareRunResources runs caller admission control with the request context
// before workspace pinning or Record mutations (such as goBack), returning the
// combined release callback on success or cleaning up on refusal.
func (h *Harness) prepareRunResources(ctx context.Context, id string, run plannedRun, tools mcpTools, hold func()) (func(), error) {
	admitRelease, err := h.admit.admit(ctx, h.runner, id, run.agent)
	if err != nil {
		hold()
		h.unreserve(id)
		return nil, err
	}
	pinned, err := h.pin(id, run.facts.workspace)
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
}

// plan reads what a Run of p needs, or refuses it. It reserves nothing.
func (h *Harness) plan(ctx context.Context, id string, p contract.Prompt, mode attachMode) (plannedRun, error) {
	if strings.TrimSpace(p.Text) == "" {
		return plannedRun{}, models.ErrorOf(models.CodeInvalidArgument, "harness: the prompt is blank")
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
	return plannedRun{facts: f, prompt: p, model: model, effort: effort, agent: agent}, nil
}

// launch runs request in a goroutine under the Harness's context, which no
// request cancels, and waits for its admission. The Run counts as ended at
// its run_ended, while the admission stays held until the Runner releases it
// after any follow-on Runs settle.
func (h *Harness) launch(request host.RunRequest, release func()) error {
	h.markLaunched(request.SessionID)
	finish := sync.OnceFunc(func() {
		if release != nil {
			release()
		}
		h.clearAdmission(request.SessionID)
		h.runs.Done()
	})
	lease := &runLease{release: finish, pin: h.mcpPin(request.SessionID)}
	runCtx := context.WithValue(h.ctx, runLeaseKey{}, lease)
	admitted := make(chan struct{})
	refused := make(chan error, 1)
	h.runs.Go(func() { h.streamLaunchedRun(runCtx, request, lease, admitted, refused) })
	select {
	case <-admitted:
		return nil
	case err := <-refused:
		return err
	}
}

func (h *Harness) streamLaunchedRun(runCtx context.Context, request host.RunRequest, lease *runLease, admitted chan<- struct{}, refused chan<- error) {
	defer func() {
		// [LIVENESS] a refusal before admission leaves the launch responsible for releasing pins and admission state.
		if rel, ok := lease.take(); ok {
			rel()
		}
	}()
	var once sync.Once
	var started atomic.Value
	end := func(run models.RunID) {
		once.Do(func() { h.runEnded(request.SessionID, run) })
	}
	called := false
	_, err := h.runner.StreamRunAdmitted(runCtx, request, func() {
		called = true
		close(admitted)
	}, func(event core.Event) error {
		h.observeLaunchedEvent(request.SessionID, event, &started, end)
		return nil
	})
	if called {
		h.storeTitle(request.SessionID)
	}
	run, _ := started.Load().(models.RunID)
	end(run)
	if !called {
		refused <- orDefaultError(err, errNotRun)
	}
}

func (h *Harness) observeLaunchedEvent(id string, event core.Event, started *atomic.Value, end func(models.RunID)) {
	switch e := event.(type) {
	case core.RunStarted:
		started.Store(e.RunID)
		h.runStarted(id, e.RunID)
	case core.RunEnded:
		end(e.RunID)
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
		f.model, f.effort, f.ran, f.forked = model, effort, true, false
		if versions, ok := update[contract.SessionVersions]; ok {
			f.versions = versions
		}
		if raw, ok := update[contract.SessionMCPTools]; ok && marshalFrozenMCP(f.frozenMCP) == raw {
			f.frozenMCPDirty = false
			f.mcpInStore = true
			f.rawMCP = raw
		}
		if title, ok := update[contract.SessionTitle]; ok {
			f.title = title
			if f.reported == title {
				f.reported = ""
			}
		}
	}
	h.mu.Unlock()
	h.hub.send(contract.NoticeSessions)
}
