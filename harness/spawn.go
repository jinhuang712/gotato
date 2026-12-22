package harness

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
)

const spawnDescription = "Hand a task to another Session. You decide what it runs on: your own model and effort unless you name others, with your tools and workspace. It has a context of its own, so what it reads does not fill yours. " +
	"Default mode='wait' runs inline and returns the answer (multiple spawn calls in one turn run concurrently). " +
	"Use mode='notify' for background work that reports back when done, mode='detach' for an independent top-level Session with no callback, " +
	"context='fork' to inherit this Session's history and prompt cache, after/every/cron for delayed or recurring schedules, " +
	"and optional output ('none' for completion status only, or an exact format specification; omit for one concise final reply)."

// SubagentsDisabled reports whether subagent tools (spawn and send) are
// disabled for a Session. A Session it cannot read reports false.
func (h *Harness) SubagentsDisabled(session models.SessionID) bool {
	if session == "" {
		return false
	}
	f, err := h.facts(context.Background(), string(session))
	return err == nil && f.noSubagents
}

// sessionOrchSource offers spawn and send to Sessions that have not disabled subagents.
type sessionOrchSource struct {
	h     *Harness
	tools []models.Tool
}

var _ core.ToolSource = sessionOrchSource{}

func (s sessionOrchSource) Tools(ctx context.Context) ([]models.Tool, error) {
	if s.h.SubagentsDisabled(host.SessionIDFromContext(ctx)) {
		return nil, nil
	}
	return s.tools, nil
}

// spawnTool builds the Harness's spawn tool.
func (h *Harness) spawnTool() models.Tool {
	schema, err := models.NewFuncTool(contract.ToolSpawn, spawnDescription,
		func(context.Context, contract.SpawnArgs) (string, error) { return "", nil })
	if err != nil {
		panic(fmt.Sprintf("harness: build %s: %v", contract.ToolSpawn, err))
	}
	spec := schema.Spec()
	spec.Effect = models.ToolEffectDestructive
	spec.Sequential = false
	return &proxyTool{spec: spec, run: h.runSpawn}
}

func (h *Harness) runSpawn(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
	if h.isDraining() {
		return failedToolResult("Cannot spawn: the daemon is shutting down."), nil
	}
	if h.SubagentsDisabled(use.SessionID) {
		return failedToolResult("Subagents are disabled for this session."), nil
	}
	var args contract.SpawnArgs
	if err := json.Unmarshal(use.Arguments, &args); err != nil {
		return failedToolResult("Invalid spawn arguments: " + err.Error()), nil
	}
	plan, errMsg := h.validateSpawn(args)
	if errMsg != "" {
		return failedToolResult(errMsg), nil
	}
	callerID := string(use.SessionID)
	group, callerFacts, err := h.ensureCollabGroup(ctx, callerID)
	if err != nil {
		return failedToolResult("Cannot read caller session: " + err.Error()), nil
	}
	// [LIVENESS] Enforce max depth inside Execute rather than mutating request.Tools so forked children keep prompt-cache prefix alignment.
	if callerFacts.spawnDepth >= defaultMaxSpawnDepth {
		return failedToolResult("Maximum spawn depth reached; complete this task directly."), nil
	}
	model, effort, workspace, errMsg := h.resolveSpawnRuntime(callerFacts, plan)
	if errMsg != "" {
		return failedToolResult(errMsg), nil
	}
	req := spawnLaunch{
		callerID: callerID, callID: string(use.CallID), group: group,
		caller: callerFacts, model: model, effort: effort, workspace: workspace, plan: plan,
	}
	if plan.schedKind != "" {
		return h.scheduleSpawn(req)
	}
	return h.executeSpawn(ctx, req, progress)
}

func (h *Harness) resolveSpawnRuntime(caller facts, plan validatedSpawn) (model, effort, workspace, errMsg string) {
	setup := h.setup()
	var err error
	model, effort, err = h.choose(setup, caller, contract.Prompt{Model: plan.model, Effort: plan.effort})
	if err != nil {
		return "", "", "", err.Error() + ". " + offeredModels(cmp.Or(caller.model, setup.Default.Model), setup.Models)
	}
	workspace = caller.workspace
	if plan.workspace != "" {
		workspace, err = h.resolveWorkspace(plan.workspace)
		if err != nil {
			return "", "", "", err.Error()
		}
	}
	return model, effort, workspace, ""
}

// offeredModels says after a refusal what a spawn can run on: the caller's own
// model first, since that one is known to answer, then the others offered.
func offeredModels(own string, models []contract.ModelInfo) string {
	names := make([]string, len(models))
	for i, m := range models {
		names[i] = m.ID
		if len(m.Efforts) > 0 {
			names[i] += " (effort " + strings.Join(m.Efforts, ", ") + ")"
		}
	}
	return "Nothing was started. Leave model out to run on your own, " + own + ". The others offered, not checked to answer: " + strings.Join(names, "; ") + "."
}

type spawnLaunch struct {
	callerID  string
	callID    string
	group     string
	caller    facts
	model     string
	effort    string
	workspace string
	plan      validatedSpawn
}

func (h *Harness) executeSpawn(ctx context.Context, req spawnLaunch, progress models.ToolProgressFunc) (models.ToolResult, error) {
	startedAt := time.Now()
	if !h.orch.acquireSpawnSlot() {
		return failedToolResult(fmt.Sprintf("Maximum concurrent spawned sessions (%d) reached; wait for existing work to finish.", maxConcurrentSpawns)), nil
	}
	child, err := h.createSpawnedSession(ctx, req)
	if err != nil {
		h.orch.releaseSpawnSlot()
		return failedToolResult("Cannot create spawned session: " + err.Error()), nil
	}
	childPrompt := buildSpawnPrompt(spawnPromptSpec{
		ctxMode: req.plan.ctxMode, mode: req.plan.mode, callerID: req.callerID,
		output: req.plan.output, prompt: req.plan.prompt,
	})
	var stats *spawnStats
	var onEvent func(core.Event)
	if req.plan.mode == contract.SpawnModeWait {
		stats = newSpawnStats(startedAt)
		onEvent = spawnEventHook(stats, progress)
	}
	handle, err := h.startRunHandle(ctx, child.ID, contract.Prompt{
		Text:   childPrompt,
		Model:  req.model,
		Effort: req.effort,
	}, onEvent)
	if err != nil {
		h.orch.releaseSpawnSlot()
		if isHelperMode(req.plan.mode) {
			_ = h.runner.DeleteSession(context.WithoutCancel(h.ctx), child.ID)
		}
		return failedToolResult("Cannot start spawned session: " + err.Error()), nil
	}
	switch req.plan.mode {
	case contract.SpawnModeWait:
		return h.awaitSpawn(ctx, spawnWait{childID: child.ID, model: req.model, output: req.plan.output, handle: handle, stats: stats})
	case contract.SpawnModeNotify:
		h.watchNotifySpawn(child.ID, req.callerID, handle)
		return spawnAsyncResult(child.ID, req.plan.mode, millisSince(startedAt), fmt.Sprintf("Started background session %s (will notify when done).", child.ID)), nil
	default:
		h.watchDetachSpawn(handle)
		return spawnAsyncResult(child.ID, req.plan.mode, millisSince(startedAt), fmt.Sprintf("Started independent session %s.", child.ID)), nil
	}
}

func effectiveCacheKey(f facts, id string) string {
	return orDefault(f.cacheKey, host.CacheKey(id))
}

func (h *Harness) createSpawnedSession(ctx context.Context, req spawnLaunch) (record.Info, error) {
	meta := map[string]string{
		contract.SessionParent:      req.callerID,
		contract.SessionCollabGroup: req.group,
		contract.SessionSpawnMode:   req.plan.mode,
		contract.SessionSpawnDepth:  strconv.Itoa(req.caller.spawnDepth + 1),
	}
	if req.callID != "" {
		meta[contract.SessionSpawnCall] = req.callID
	}
	if req.workspace != "" {
		meta[contract.SessionWorkspace] = req.workspace
	}
	if req.plan.output == contract.SpawnOutputNone {
		meta[contract.SessionSpawnOutput] = contract.SpawnOutputNone
	}
	if req.plan.ctxMode == contract.SpawnContextFork {
		return h.forkSpawnedSession(ctx, req, meta)
	}
	agent, err := h.ensureProfile(req.model, req.effort)
	if err != nil {
		return record.Info{}, err
	}
	var cacheKey string
	if req.callerID != "" {
		// [CONTRACT] Share caller's prompt cache key and frozen tool state so fresh parallel children hit the warmed static prefix on Turn 1.
		cacheKey = effectiveCacheKey(req.caller, req.callerID)
		h.inheritMCP(req.callerID, meta)
		if rem := h.rememberFrozenState(req.callerID); rem != "" {
			meta[contract.SessionRememberTool] = rem
		}
	}
	info, err := h.runner.CreateSession(ctx, host.CreateSessionRequest{
		Agent:    agent,
		CacheKey: cacheKey,
		Metadata: meta,
	})
	if err != nil {
		return record.Info{}, err
	}
	h.resetFacts(info.ID, factsOfInfo(info))
	h.hub.send(contract.NoticeSessions)
	return info, nil
}

func (h *Harness) forkSpawnedSession(ctx context.Context, req spawnLaunch, meta map[string]string) (record.Info, error) {
	// [CONTRACT] Preserve caller attachment folder and in-memory frozen MCP list for prompt cache alignment.
	meta[contract.SessionFiles] = req.caller.filesOf(req.callerID)
	meta[contract.SessionForked] = "true"
	h.inheritMCP(req.callerID, meta)
	if rem := h.rememberFrozenState(req.callerID); rem != "" {
		meta[contract.SessionRememberTool] = rem
	}
	forkReq := host.ForkRequest{
		SessionID: req.callerID,
		Clone:     req.plan.mode == contract.SpawnModeDetach,
		Metadata:  meta,
	}
	if forkReq.Clone {
		doc, err := h.runner.Record(ctx, req.callerID)
		if err != nil {
			return record.Info{}, err
		}
		forkReq.At = doc.Seq
		forkReq.DropNotices = staleNotices
	}
	info, err := h.runner.Fork(ctx, forkReq)
	if err != nil {
		return record.Info{}, err
	}
	h.resetFacts(info.ID, factsOfInfo(info))
	h.hub.send(contract.NoticeSessions)
	return info, nil
}

type spawnPromptSpec struct {
	ctxMode  string
	mode     string
	callerID string
	output   string
	prompt   string
}

func buildSpawnPrompt(spec spawnPromptSpec) string {
	var prefix []string
	if spec.ctxMode == contract.SpawnContextFork {
		prefix = append(prefix, "Note: You are a forked session split off mid-turn from an active conversation. Any interrupted or unfinished tool call immediately above belongs to the parent session — do not re-run it; focus only on the task below.")
	}
	if spec.mode != contract.SpawnModeWait && spec.callerID != "" {
		prefix = append(prefix, fmt.Sprintf("Origin session: %s (you can communicate with it using send if needed).", spec.callerID))
	}
	prefix = append(prefix, spawnDisciplineLine(spec.mode, spec.output))
	return strings.Join(prefix, "\n") + "\n\n" + spec.prompt
}

func spawnDisciplineLine(mode, output string) string {
	base := "Spawned session rules: Stay focused on the task below. Batch independent read/bash calls in parallel within one turn, use targeted searches instead of reading whole files, and stop as soon as you have the answer. Do not write narration or progress text between tool calls"
	if isHelperMode(mode) {
		base += ", and do not call update_session."
	} else {
		base += "."
	}
	switch output {
	case contract.SpawnOutputNone:
		return base + " Do not write a summary or reply body; finish silently once done (if a token is required to finish, reply only OK)."
	case "":
		return base + " Emit one concise final reply at the very end with exact facts, paths, and symbols — no preamble, no filler, and no restating the prompt."
	default:
		return base + " Emit only one final reply strictly matching this required format with no extra prose: " + output
	}
}

type spawnWait struct {
	childID string
	model   string
	output  string
	handle  *launchHandle
	stats   *spawnStats
}

func (h *Harness) awaitSpawn(ctx context.Context, w spawnWait) (models.ToolResult, error) {
	defer h.orch.releaseSpawnSlot()
	meta := map[string]string{
		contract.MetaSessionID:  w.childID,
		contract.MetaSpawnMode:  contract.SpawnModeWait,
		contract.MetaChildModel: w.model,
	}
	select {
	case outcome := <-w.handle.done:
		w.stats.writeMetadata(meta)
		return spawnWaitResult(w.childID, w.output, meta, outcome), nil
	case <-ctx.Done():
		w.stats.writeMetadata(meta)
		// [LIVENESS] Return inside core's 500ms cancel grace with session_id intact and abort child on a detached context.
		runID := w.handle.runID()
		h.orch.wg.Go(func() {
			abortCtx, cancel := context.WithTimeout(context.Background(), spawnCancelTimeout)
			defer cancel()
			if runID != "" {
				_ = h.runner.AbortSession(abortCtx, w.childID, host.AbortRun(runID))
			} else {
				_ = h.runner.AbortSession(abortCtx, w.childID)
			}
		})
		return models.ToolResult{
			Status:    models.ToolResultStatusCanceled,
			SafeError: fmt.Sprintf("Spawned session %s was canceled.", w.childID),
			Metadata:  meta,
		}, nil
	}
}

func spawnWaitResult(childID, output string, meta map[string]string, outcome runOutcome) models.ToolResult {
	outMeta := maps.Clone(meta)
	if outcome.err != nil && outcome.response.Result.Status == "" {
		outMeta[contract.MetaRunStatus] = string(core.RunStatusFailed)
		return models.ToolResult{
			Status:    models.ToolResultStatusFailed,
			SafeError: fmt.Sprintf("Spawned session %s failed: %v", childID, outcome.err),
			Metadata:  outMeta,
		}
	}
	status := outcome.response.Result.Status
	outMeta[contract.MetaRunStatus] = string(status)
	text := strings.TrimSpace(outcome.response.FinalText)
	if status != core.RunStatusCompleted {
		msg := fmt.Sprintf("Spawned session %s ended with status %s.", childID, status)
		if outcome.response.Result.Error != nil {
			msg = fmt.Sprintf("Spawned session %s ended with %s: %s", childID, status, outcome.response.Result.Error.Message)
		}
		if text != "" {
			msg += "\n\nPartial output:\n" + text
		}
		return models.ToolResult{
			Status:    models.ToolResultStatusFailed,
			SafeError: msg,
			Metadata:  outMeta,
		}
	}
	if output == contract.SpawnOutputNone {
		text = fmt.Sprintf("Completed (session %s).", childID)
	} else if text == "" {
		text = fmt.Sprintf("(session %s completed with no text reply)", childID)
	}
	return models.ToolResult{
		Status:   models.ToolResultStatusOK,
		Metadata: outMeta,
		Content:  []models.ContentPart{{Kind: models.ContentKindText, Text: text}},
	}
}

func spawnAsyncResult(childID, mode string, latencyMS float64, text string) models.ToolResult {
	return models.ToolResult{
		Status: models.ToolResultStatusOK,
		Metadata: map[string]string{
			contract.MetaSessionID:      childID,
			contract.MetaSpawnMode:      mode,
			contract.MetaSpawnLatencyMS: formatLatencyMS(latencyMS),
		},
		Content: []models.ContentPart{{Kind: models.ContentKindText, Text: text}},
	}
}

func (h *Harness) watchNotifySpawn(childID, parentID string, handle *launchHandle) {
	// [CONCURRENCY] counted before the spawn call returns and until the report is admitted, so a Client never sees the parent idle with a report on its way.
	h.orch.expectReport(parentID)
	h.orch.wg.Go(func() {
		defer h.orch.settleReport(parentID)
		select {
		case outcome := <-handle.done:
			// [LIVENESS] Release the spawn slot once the child Run exits instead of holding it across parent callback delivery.
			h.orch.releaseSpawnSlot()
			status := outcome.response.Result.Status
			text := outcome.response.FinalText
			if status == "" && outcome.err != nil {
				status = core.RunStatusFailed
				text = outcome.err.Error()
			}
			h.deliverNotify(childID, parentID, status, text)
		case <-h.ctx.Done():
			h.orch.releaseSpawnSlot()
		}
	})
}

func (h *Harness) watchDetachSpawn(handle *launchHandle) {
	h.orch.wg.Go(func() {
		defer h.orch.releaseSpawnSlot()
		select {
		case <-handle.done:
		case <-h.ctx.Done():
		}
	})
}

func forwardSpawnProgress(progress models.ToolProgressFunc) func(core.Event) {
	return func(e core.Event) {
		switch ev := e.(type) {
		case core.TurnStarted:
			progress(fmt.Sprintf("turn %d\n", ev.Turn))
		case core.ToolStarted:
			progress(fmt.Sprintf("running %s\n", ev.ToolID))
		}
	}
}
