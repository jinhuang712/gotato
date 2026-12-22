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

const spawnDescription = "Start another Session to work on a task. With just a `prompt`, you get its reply and Session ID. " +
	"Calls in one turn run in parallel. You can also run it in the background, schedule it, or let it work independently."

// SubagentsDisabled reports whether subagent tools (spawn, send, peek and
// control) are disabled for a Session. A Session it cannot read reports false.
func (h *Harness) SubagentsDisabled(session models.SessionID) bool {
	if session == "" {
		return false
	}
	f, err := h.facts(context.Background(), string(session))
	return err == nil && f.noSubagents
}

// subagentTools are spawn, send, peek and control, for a Session that has not
// disabled subagents. They run behind call as the rest of Gotato's own tools do.
// [CONTRACT] a Session that disabled subagents gets none of them, so no notice tells of them and neither pick nor call reaches them.
func (h *Harness) subagentTools(id models.SessionID) []models.Tool {
	if h.SubagentsDisabled(id) {
		return nil
	}
	return []models.Tool{h.spawnTool(), h.sendTool(), h.peekTool(), h.controlTool()}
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
	return "Nothing was started. Set model to your own, " + own + ", or to another one offered, not checked to answer: " + strings.Join(names, "; ") + "."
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
		// [LIVENESS] The caller reads no message until this call returns, so from before the child runs no send may wait for it through the child.
		h.orch.waits.beginSpawn(req.callerID, child.ID)
		defer h.orch.waits.endSpawn(child.ID)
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
		return h.awaitSpawn(ctx, spawnWait{childID: child.ID, model: req.model, hint: req.presetHint(), output: req.plan.output, handle: handle, stats: stats})
	case contract.SpawnModeNotify:
		h.watchNotifySpawn(child.ID, req.callerID, req.presetHint(), handle)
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
	if len(req.caller.mcpOff) > 0 {
		meta[contract.SessionMCPOff] = joinServers(req.caller.mcpOff)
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
		// [CONTRACT] Share caller's prompt cache key so fresh parallel children hit the warmed static prefix on Turn 1.
		cacheKey = effectiveCacheKey(req.caller, req.callerID)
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
	// [CONTRACT] Preserve the caller's attachment folder, which the messages above name.
	meta[contract.SessionFiles] = req.caller.filesOf(req.callerID)
	meta[contract.SessionForked] = "true"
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

type spawnWait struct {
	childID string
	model   string
	// hint is what a failure adds, or nothing.
	hint   string
	output string
	handle *launchHandle
	stats  *spawnStats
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
		result := spawnWaitResult(w.childID, w.output, meta, outcome)
		if result.Status == models.ToolResultStatusFailed {
			result.SafeError += w.hint
		}
		return result, nil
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
	status, text := outcome.report()
	outMeta[contract.MetaRunStatus] = string(status)
	if status != core.RunStatusCompleted {
		return models.ToolResult{
			Status:    models.ToolResultStatusFailed,
			SafeError: strings.TrimSpace(fmt.Sprintf("Spawned session %s ended with %s.\n%s", childID, status, text)),
			Metadata:  outMeta,
		}
	}
	if output == contract.SpawnOutputNone {
		text = fmt.Sprintf("Completed (session %s).", childID)
	} else if text == "" {
		text = fmt.Sprintf("(session %s completed with no text reply)", childID)
	} else if output == "" {
		// [CONTRACT] The caller reads only this text, so it names the Session a send can follow up on; a reply in a required format stays as written.
		text = fmt.Sprintf("[spawn session=%s]\n%s", childID, text)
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

func (h *Harness) watchNotifySpawn(childID, parentID, hint string, handle *launchHandle) {
	// [CONCURRENCY] counted before the spawn call returns and until the report is admitted, so a Client never sees the parent idle with a report on its way.
	h.orch.expectReport(parentID, childID)
	h.orch.beginDelivery(parentID, childID)
	h.orch.wg.Go(func() {
		defer h.orch.endDelivery(parentID, childID)
		defer h.orch.settleReport(parentID, childID)
		select {
		case outcome := <-handle.done:
			// [LIVENESS] Release the spawn slot once the child Run exits instead of holding it across parent callback delivery.
			h.orch.releaseSpawnSlot()
			status, text := outcome.report()
			if status == core.RunStatusFailed {
				text += hint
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
