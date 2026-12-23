package harness

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

func (h *Harness) scheduleSpawn(req spawnLaunch) (models.ToolResult, error) {
	spec := contract.ScheduleInfo{
		Kind:          req.plan.schedKind,
		Expr:          req.plan.schedExpr,
		Prompt:        req.plan.prompt,
		Mode:          req.plan.mode,
		Context:       req.plan.ctxMode,
		ParentSession: req.callerID,
		Workspace:     req.workspace,
		Model:         req.model,
		Effort:        req.effort,
		Output:        req.plan.output,
		NextRunAt:     req.plan.nextRun,
	}
	info, err := h.orch.sched.add(&scheduleEntry{
		ScheduleInfo: spec,
		CollabGroup:  req.group,
		SpawnDepth:   req.caller.spawnDepth,
		MCPOff:       slices.Clone(req.caller.mcpOff),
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
func (h *Harness) runScheduled(entry scheduleEntry) {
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
		_, _, _ = h.deliverToSession(h.ctx, entry.ParentSession, host.MessageKindSteer, text)
	}
}

// launchScheduled creates the Session of a tick and starts its Run.
func (h *Harness) launchScheduled(entry scheduleEntry) (childID string, handle *launchHandle, err error) {
	req, err := h.scheduledLaunch(entry)
	if err != nil {
		return "", nil, err
	}
	child, err := h.createSpawnedSession(h.ctx, req)
	if err != nil {
		return "", nil, err
	}
	promptText := buildSpawnPrompt(spawnPromptSpec{
		ctxMode: req.plan.ctxMode, mode: req.plan.mode, callerID: req.callerID,
		output: req.plan.output, prompt: req.plan.prompt,
	})
	handle, err = h.startRunHandle(h.ctx, child.ID, contract.Prompt{Text: promptText, Model: req.model, Effort: req.effort}, nil)
	if err != nil && isHelperMode(entry.Mode) {
		_ = h.runner.DeleteSession(context.WithoutCancel(h.ctx), child.ID)
	}
	return child.ID, handle, err
}

// scheduledLaunch is the spawn of a tick, with what its parent has now. It fails
// when that cannot be read, and takes what the entry kept once the parent is
// gone.
func (h *Harness) scheduledLaunch(entry scheduleEntry) (spawnLaunch, error) {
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

func (h *Harness) awaitScheduledOutcome(entry scheduleEntry, childID string, handle *launchHandle) {
	select {
	case outcome := <-handle.done:
		status, text := outcome.report()
		h.orch.sched.recordOutcome(entry.ID, childID, string(status))
		if entry.Mode == contract.SpawnModeNotify && entry.ParentSession != "" {
			h.deliverNotify(childID, entry.ParentSession, status, text)
		}
	case <-h.ctx.Done():
	}
}

func (s *scheduler) serveList(w http.ResponseWriter, _ *http.Request) {
	items, err := s.list()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, contract.ScheduleList{Schedules: items})
}

func (s *scheduler) serveDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.cancel(r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// now is the time of the wall clock. What a time.Time holds beside it stands
// still while the computer sleeps, and would make a schedule late by as long.
func (h *Harness) now() time.Time {
	h.orch.mu.Lock()
	clk := h.clock
	h.orch.mu.Unlock()
	if clk != nil {
		return clk()
	}
	return time.Now().Round(0)
}

func (h *Harness) setClock(clk func() time.Time) {
	h.orch.mu.Lock()
	h.clock = clk
	h.orch.mu.Unlock()
}
