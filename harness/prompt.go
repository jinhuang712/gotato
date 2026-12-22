package harness

import (
	"context"
	"net/http"
	"strings"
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
	run, err := h.plan(ctx, id, p, mode)
	if err != nil {
		return nil, err
	}
	if err := h.reserveOrWait(ctx, id); err != nil {
		return nil, err
	}
	unlockScope, err := h.lockSessionScopeForRun(ctx, id)
	if err != nil {
		h.unreserve(id)
		return nil, err
	}
	mcpVersions, release, err := h.prepareRunResources(ctx, id, &run)
	if err != nil {
		unlockScope()
		return nil, err
	}
	// [CONCURRENCY] hold cross-Daemon scope ownership for the full runLease lifetime (including queued follow-ons).
	fullRelease := func() {
		release()
		h.clearStoreScopeLease(id)
		unlockScope()
	}
	if run.rememberSlash {
		text, attached := contract.SplitAttachments(run.prompt.Text)
		run.prompt.Text = contract.JoinAttachments(rememberMessage(text, run.rememberNote, run.facts.workspace), attached)
	}
	versions, err := h.noteBefore(ctx, id, run, mcpVersions)
	if err != nil {
		fullRelease()
		h.unreserve(id)
		return nil, err
	}
	update := h.runUpdate(id, run, versions)
	request := host.RunRequest{SessionID: id, RequestID: p.RequestID, Agent: run.agent, Prompt: run.prompt.Text, Update: update}
	handle, err := h.launchWith(request, fullRelease, onEvent)
	if err != nil {
		return nil, err
	}
	h.admitted(id, run.model, run.effort, update)
	return handle, nil
}

// prepareRunResources verifies the Session was not deleted or replaced between
// plan and reservation, reloads all authoritative Session facts under the scope
// lock so versions, frozen tools, model, and workspace stay consistent across
// Daemons, runs caller admission control before workspace and MCP pinning or
// Record mutations, and returns the versions of the pinned MCP servers and the
// combined release callback on success.
func (h *Harness) prepareRunResources(ctx context.Context, id string, run *plannedRun) (mcpVersions map[string]string, release func(), err error) {
	fresh, err := h.verifyRunSession(ctx, id, run.facts.epoch)
	if err != nil {
		h.unreserve(id)
		return nil, nil, err
	}
	if err := h.reconcilePlannedAgent(run, fresh); err != nil {
		h.unreserve(id)
		return nil, nil, err
	}
	run.facts = fresh
	h.setRunWorkspace(id, fresh.workspace)
	admitRelease, err := h.admit.admit(ctx, h.runner, id, run.agent)
	if err != nil {
		h.unreserve(id)
		return nil, nil, err
	}
	pinned, err := h.pin(id, fresh.workspace)
	if err != nil {
		admitRelease()
		h.unreserve(id)
		return nil, nil, err
	}
	// The MCP servers are pinned last, so a refused Run reads no MCP file, and before the Run starts, so none it may use closes under it.
	tools, hold := h.pinMCP()
	clearMCP := h.setMCPPin(id, tools, fresh.mcp)
	return tools.versions, func() {
		clearMCP()
		pinned()
		hold()
		admitRelease()
	}, nil
}

func (h *Harness) reconcilePlannedAgent(run *plannedRun, fresh facts) error {
	if fresh.model == run.facts.model && fresh.effort == run.facts.effort {
		return nil
	}
	if run.prompt.Model != "" && run.prompt.Effort != "" {
		return nil
	}
	model, effort, err := h.choose(h.setup(), fresh, run.prompt)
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
// (workspace, versions, model, frozen tools) from the Store under the scope lock.
func (h *Harness) verifyRunSession(ctx context.Context, id, wantEpoch string) (facts, error) {
	unlock := h.sessionLife.lock(id)
	defer unlock()
	rec, err := h.openRecord(ctx, id)
	if err != nil {
		return facts{}, err
	}
	if wantEpoch != "" && rec.RecordEpoch() != wantEpoch {
		return facts{}, &models.RuntimeError{
			Code:      models.CodeInvalidState,
			Message:   "harness: session was replaced before run admission",
			NotRun:    true,
			Retryable: true,
		}
	}
	f := factsOfRecord(rec)
	compacted, err := h.compactedSinceLastRun(ctx, rec)
	if err != nil {
		return facts{}, err
	}
	if compacted {
		f.mcp = mcpNotFrozen
	}
	return h.remember(id, f), nil
}

func (h *Harness) runUpdate(id string, run plannedRun, versions string) map[string]string {
	update := h.titleUpdate(id, run.prompt.Text)
	if versions != "" {
		update[contract.SessionVersions] = versions
	}
	if run.facts.forked {
		update[contract.SessionForked] = ""
	}
	if h.usesStoreScopeLease() {
		update[scopeLeaseKey] = h.runner.Instance()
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
	rawText, _ := contract.SplitAttachments(p.Text)
	remNote, remSlash := parseRememberSlash(rawText)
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
	if pin := h.mcpPins[id]; pin != nil && pin.prefix == mcpNotFrozen {
		pin.prefix = firstPrefix(pin.sets)
		out[contract.SessionMCPTools] = pin.prefix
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
