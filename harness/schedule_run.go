package harness

import (
	"fmt"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/schedule"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// scheduleSpawn keeps the spawn for the time it is to run at.
func (h *Harness) scheduleSpawn(req spawnLaunch) (models.ToolResult, error) {
	info, err := h.orch.sched.add(&schedule.Entry{
		Kind:          req.plan.timing.Kind,
		Expr:          req.plan.timing.Expr,
		NextRunAt:     req.plan.first,
		Prompt:        req.plan.prompt,
		Mode:          req.plan.mode,
		Context:       req.plan.ctxMode,
		Output:        req.plan.output,
		ParentSession: req.callerID,
		Workspace:     req.workspace,
		Model:         req.model,
		Effort:        req.effort,
		CollabGroup:   req.group,
		SpawnDepth:    req.caller.spawnDepth,
		MCPOff:        slices.Clone(req.caller.mcpOff),
	})
	if err != nil {
		return failedToolResult("Cannot create schedule: " + err.Error()), nil
	}
	text := fmt.Sprintf("Scheduled %s (%s %q, mode=%s). Next run at %s.",
		info.ID, info.Kind, info.Expr, info.Mode, info.NextRunAt.Format(time.RFC3339))
	return models.ToolResult{
		Status: models.ToolResultStatusOK,
		Metadata: map[string]string{
			contract.MetaScheduleID: info.ID,
			contract.MetaSpawnMode:  info.Mode,
		},
		Content: []models.ContentPart{{Kind: models.ContentKindText, Text: text}},
	}, nil
}

// runScheduled runs one tick of a schedule, for which the caller holds a slot.
func (h *Harness) runScheduled(entry schedule.Entry) {
	childID, handle, err := h.launchScheduled(entry)
	switch {
	case err == nil:
		h.awaitScheduledOutcome(entry, childID, handle)
		return
	case h.isDraining():
		h.orch.sched.giveBack(entry)
		return
	}
	h.orch.sched.recordOutcome(entry.ID, childID, string(core.RunStatusFailed))
	// A schedule that comes again says so in the list alone; the parent of one that never comes back waits for its report.
	if entry.Kind != contract.ScheduleKindOnce || entry.Mode != contract.SpawnModeNotify || entry.ParentSession == "" {
		return
	}
	// [CONTRACT] a parent that a person stopped is not woken, nor one that cannot be read to tell.
	if stopped, stopErr := h.isHumanStopped(h.ctx, entry.ParentSession); !stopped && stopErr == nil {
		text := contract.FormatSpawnCallback(entry.ID, contract.SpawnStatus(core.RunStatusFailed), "The scheduled session could not start: "+err.Error())
		_, _, _ = h.sayFromAgent(h.ctx, entry.ParentSession, host.MessageKindSteer, text)
	}
}

// launchScheduled creates the Session of a tick and starts its Run. childID is
// empty when there is no Session left.
func (h *Harness) launchScheduled(entry schedule.Entry) (childID string, handle *launchHandle, err error) {
	req, err := h.scheduledLaunch(entry)
	if err != nil {
		return "", nil, err
	}
	child, err := h.createSpawnedSession(h.ctx, req)
	if err != nil {
		return "", nil, err
	}
	return h.startChild(h.ctx, child.ID, req, nil)
}

// scheduledLaunch is the spawn of a tick, with what its parent has now. It fails
// when that cannot be read, and takes what the entry kept once the parent is
// gone.
func (h *Harness) scheduledLaunch(entry schedule.Entry) (spawnLaunch, error) {
	ctxMode := contract.SpawnContextFresh
	caller := facts{
		workspace: entry.Workspace, model: entry.Model, effort: entry.Effort,
		spawnDepth: entry.SpawnDepth, mcpOff: slices.Clone(entry.MCPOff),
	}
	parent, err := h.facts(h.ctx, entry.ParentSession)
	switch {
	case entry.ParentSession == "":
	case isNotFound(err):
		// [CONCURRENCY] a delete after entry was copied gave the schedule the parent's last switches before the parent went.
		if caller.mcpOff, err = h.orch.sched.keptMCPOff(entry); err != nil {
			return spawnLaunch{}, err
		}
	case err != nil:
		return spawnLaunch{}, err
	case entry.Context == contract.SpawnContextFork:
		caller, ctxMode = parent, contract.SpawnContextFork
	default:
		caller.cacheKey, caller.mcpOff = parent.cacheKey, parent.mcpOff
	}
	return spawnLaunch{
		callerID:  entry.ParentSession,
		group:     entry.CollabGroup,
		caller:    caller,
		model:     entry.Model,
		effort:    entry.Effort,
		workspace: entry.Workspace,
		plan: validatedSpawn{
			prompt:  contract.FormatScheduledPrompt(entry.ID, entry.Expr, entry.Prompt),
			mode:    entry.Mode,
			ctxMode: ctxMode,
			output:  entry.Output,
		},
	}, nil
}

func (h *Harness) awaitScheduledOutcome(entry schedule.Entry, childID string, handle *launchHandle) {
	select {
	case outcome := <-handle.done:
		status, text := outcome.reply()
		h.orch.sched.recordOutcome(entry.ID, childID, string(status))
		if entry.Mode == contract.SpawnModeNotify && entry.ParentSession != "" {
			h.deliverFound(childID, entry.ParentSession, status, text)
		}
	case <-h.ctx.Done():
	}
}
