package harness

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/tool"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
)

const spawnDescription = "Start another Session to work on a task. With just a `prompt`, you get its reply and Session ID. " +
	"Calls in one turn run in parallel. You can also run it in the background, schedule it, or let it work independently."

// SubagentsDisabled reports whether subagent tools (spawn, send, peek and
// control) are disabled for a Session. It fails when the Session cannot be read.
func (h *Harness) SubagentsDisabled(session models.SessionID) (bool, error) {
	if session == "" {
		return false, nil
	}
	f, err := h.facts(context.Background(), string(session))
	return f.noSubagents, err
}

// subagentTools are spawn, send, peek and control, for a Session that has not
// disabled subagents. They run behind call as the rest of Gotato's own tools do.
// [CONTRACT] a Session that disabled subagents gets none of them, so no notice tells of them and neither pick nor call reaches them.
func (h *Harness) subagentTools(id models.SessionID) ([]models.Tool, error) {
	if off, err := h.SubagentsDisabled(id); off || err != nil {
		return nil, err
	}
	return []models.Tool{h.spawnTool(), h.sendTool(), h.peekTool(), h.controlTool()}, nil
}

// spawnTool builds the Harness's spawn tool.
func (h *Harness) spawnTool() models.Tool {
	return &proxyTool{run: h.runSpawn, spec: tool.Spec[contract.SpawnArgs](contract.ToolSpawn, spawnDescription, models.ToolEffectDestructive)}
}

func (h *Harness) runSpawn(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
	args, refusal := subagentCall[contract.SpawnArgs](h, use, contract.ToolSpawn, "spawn")
	if refusal != "" {
		return failedToolResult(refusal), nil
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
	from := contract.Sender{Kind: contract.SenderCaller, ID: callerID}
	req := spawnLaunch{callerID: callerID, from: from, callID: string(use.CallID), group: group, caller: callerFacts, plan: plan}
	if errMsg := h.placeSpawn(&req); errMsg != "" {
		return failedToolResult(errMsg), nil
	}
	if !plan.first.IsZero() {
		return h.scheduleSpawn(req), nil
	}
	return h.executeSpawn(ctx, req, progress), nil
}

// placeSpawn gives req the model, the effort and the workspace that its plan names
// or its caller has, or says why the spawn is refused.
func (h *Harness) placeSpawn(req *spawnLaunch) (refusal string) {
	setup := h.setup()
	var err error
	req.model, req.effort, err = h.choose(setup, req.caller, contract.Prompt{Model: req.plan.model, Effort: req.plan.effort})
	if err != nil {
		return err.Error() + ". " + offeredModels(cmp.Or(req.caller.model, setup.DefaultModel), setup.Models)
	}
	if req.workspace = req.caller.workspace; req.plan.workspace == "" {
		return ""
	}
	if req.workspace, err = h.resolveWorkspace(req.plan.workspace); err != nil {
		return err.Error()
	}
	return ""
}

// offeredModels says after a refusal what a spawn can run on: the caller's own
// model first, since that one is known to answer, then the others offered.
func offeredModels(own string, offered []contract.ModelInfo) string {
	names := make([]string, len(offered))
	for i, m := range offered {
		names[i] = m.ID
		if len(m.Efforts) > 0 {
			names[i] += " (effort " + strings.Join(m.Efforts, ", ") + ")"
		}
	}
	return "Nothing was started. Set model to your own, " + own + ", or to another one offered, not checked to answer: " + strings.Join(names, "; ") + "."
}

// spawnLaunch is a spawn that nothing refuses so far.
type spawnLaunch struct {
	callerID string
	// from is who gives the Session its task: the caller, or the schedule.
	from      contract.Sender
	callID    string
	group     string
	caller    facts
	model     string
	effort    string
	workspace string
	plan      validatedSpawn
}

// executeSpawn makes the Session of a spawn and starts its Run, and waits for that
// in the mode that does.
func (h *Harness) executeSpawn(ctx context.Context, req spawnLaunch, progress models.ToolProgressFunc) models.ToolResult {
	startedAt := time.Now()
	if refusal := h.admitSpawn(req.callerID, req.plan.mode); refusal != "" {
		return failedToolResult(refusal)
	}
	child, err := h.createSpawnedSession(ctx, req)
	if err != nil {
		h.releaseSlot()
		return failedToolResult("Cannot create spawned session: " + err.Error())
	}
	if req.plan.mode == contract.SpawnModeWait {
		return h.spawnAndWait(ctx, child.ID, req, newSpawnStats(startedAt, progress))
	}
	handle, err := h.startChild(ctx, child.ID, req, nil)
	if err != nil {
		h.releaseSlot()
		return notStarted(err)
	}
	text := fmt.Sprintf("Started independent session %s.", child.ID)
	if req.plan.mode == contract.SpawnModeNotify {
		h.watchNotifySpawn(child.ID, req.callerID, req.presetHint(), handle)
		text = fmt.Sprintf("Started background session %s (will notify when done).", child.ID)
	} else {
		h.watchDetachSpawn(handle)
	}
	return textToolResult(text, map[string]string{
		contract.MetaSessionID:      child.ID,
		contract.MetaSpawnMode:      req.plan.mode,
		contract.MetaSpawnLatencyMS: formatLatencyMS(millisSince(startedAt)),
	})
}

func notStarted(err error) models.ToolResult {
	return failedToolResult("Cannot start spawned session: " + err.Error())
}

// startChild starts the Run of a Session that createSpawnedSession made. One that
// cannot start is deleted again, in every mode: it holds nothing of its own, and
// nobody is told of it.
func (h *Harness) startChild(ctx context.Context, childID string, req spawnLaunch, onEvent func(core.Event)) (*launchHandle, error) {
	first := spoken{from: &req.from, lead: req.rules(), RequestID: contract.AgentRequestID(req.callerID), Text: req.plan.prompt, Model: req.model, Effort: req.effort}
	handle, err := h.startRun(ctx, childID, first, onEvent)
	if err != nil {
		// [LIMITATION] one that the store does not delete now stays, as an empty Session.
		_ = h.runner.DeleteSession(context.WithoutCancel(h.ctx), childID)
		return nil, err
	}
	return handle, nil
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
	if req.plan.title != "" {
		meta[contract.SessionTitle] = req.plan.title
	}
	if req.workspace != "" {
		meta[contract.SessionWorkspace] = req.workspace
	}
	if req.plan.output == contract.SpawnOutputNone {
		meta[contract.SessionSpawnOutput] = contract.SpawnOutputNone
	}
	if req.plan.locked {
		meta[contract.SessionLocked] = metadataTrue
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
		cacheKey = cmp.Or(req.caller.cacheKey, host.CacheKey(req.callerID))
	}
	info, err := h.runner.CreateSession(ctx, host.CreateSessionRequest{
		Agent:    agent,
		CacheKey: cacheKey,
		Metadata: meta,
	})
	if err != nil {
		return record.Info{}, err
	}
	h.sessionMade(info)
	return info, nil
}

func (h *Harness) forkSpawnedSession(ctx context.Context, req spawnLaunch, meta map[string]string) (record.Info, error) {
	forkReq := host.ForkRequest{
		SessionID: req.callerID,
		Clone:     req.plan.mode == contract.SpawnModeDetach,
		Metadata:  joined(startOfFork(req.callerID, req.caller), meta),
	}
	if req.plan.title != "" {
		forkReq.Metadata[contract.SessionTitleBy] = ""
	}
	if forkReq.Clone {
		doc, err := h.runner.Record(ctx, req.callerID)
		if err != nil {
			return record.Info{}, err
		}
		forkReq.At = doc.Seq
		forkReq.DropNotices = postoffice.OfOneRun()
	}
	info, err := h.runner.Fork(ctx, forkReq)
	if err != nil {
		return record.Info{}, err
	}
	h.sessionMade(info)
	return info, nil
}

// spawnAndWait starts the Run of the helper childID and returns its reply as the
// result of the call. It holds the slot of the spawn, and gives it back.
func (h *Harness) spawnAndWait(ctx context.Context, childID string, req spawnLaunch, stats *spawnStats) models.ToolResult {
	defer h.releaseSlot()
	// [LIVENESS] the caller reads no message until this call returns, so from before the child runs no send may wait for it through the child.
	h.waits.beginSpawn(req.callerID, childID)
	defer h.waits.endSpawn(childID)
	handle, err := h.startChild(ctx, childID, req, stats.observe)
	if err != nil {
		return notStarted(err)
	}
	meta := map[string]string{
		contract.MetaSessionID:  childID,
		contract.MetaSpawnMode:  contract.SpawnModeWait,
		contract.MetaChildModel: req.model,
	}
	select {
	case outcome := <-handle.done:
		stats.writeMetadata(meta)
		result := spawnWaitResult(childID, req.plan.output, meta, outcome)
		if result.Status == models.ToolResultStatusFailed {
			result.SafeError += req.presetHint()
		}
		return result
	case <-ctx.Done():
		stats.writeMetadata(meta)
		// [LIVENESS] the call returns within the grace core gives a canceled one, so the child is stopped beside it.
		h.work.Go(func() { h.stopChild(childID, handle.runID()) })
		return models.ToolResult{
			Status:    models.ToolResultStatusCanceled,
			SafeError: fmt.Sprintf("Spawned session %s was canceled.", childID),
			Metadata:  meta,
		}
	}
}

// stopChild ends the Run of a helper whose caller is gone: run, or whichever goes
// when run is not known.
func (h *Harness) stopChild(childID string, run models.RunID) {
	ctx, cancel := context.WithTimeout(context.Background(), spawnCancelTimeout)
	defer cancel()
	var which []host.AbortOption
	if run != "" {
		which = append(which, host.AbortRun(run))
	}
	_ = h.runner.AbortSession(ctx, childID, which...)
}

// spawnWaitResult is the result of a spawn call whose helper ended with outcome.
func spawnWaitResult(childID, output string, meta map[string]string, outcome runOutcome) models.ToolResult {
	status, text := outcome.reply()
	meta[contract.MetaRunStatus] = string(status)
	if status != core.RunStatusCompleted {
		return models.ToolResult{
			Status:    models.ToolResultStatusFailed,
			SafeError: strings.TrimSpace(fmt.Sprintf("Spawned session %s ended with %s.\n%s", childID, status, text)),
			Metadata:  meta,
		}
	}
	switch {
	case output == contract.SpawnOutputNone:
		text = fmt.Sprintf("Completed (session %s).", childID)
	case text == "":
		text = fmt.Sprintf("(session %s completed with no text reply)", childID)
	case output == "":
		// [CONTRACT] The caller reads only this text, so it names the Session a send can follow up on; a reply in a required format stays as written.
		text = fmt.Sprintf("[spawn session=%s]\n%s", childID, text)
	}
	return textToolResult(text, meta)
}

func (h *Harness) watchNotifySpawn(childID, parentID, hint string, handle *launchHandle) {
	// [CONCURRENCY] counted before the spawn call returns and until the report is admitted, so a Client never sees the parent idle with a report on its way.
	one := h.reports.expect(childID, parentID)
	h.work.Go(func() {
		defer h.reports.came(one)
		select {
		case outcome := <-handle.done:
			// [LIVENESS] Release the spawn slot once the child Run exits instead of holding it across parent callback delivery.
			h.releaseSlot()
			status, text := outcome.reply()
			if status == core.RunStatusFailed {
				text += hint
			}
			h.deliver(one, status, text)
		case <-h.ctx.Done():
			h.releaseSlot()
		}
	})
}

func (h *Harness) watchDetachSpawn(handle *launchHandle) {
	h.work.Go(func() {
		defer h.releaseSlot()
		select {
		case <-handle.done:
		case <-h.ctx.Done():
		}
	})
}
