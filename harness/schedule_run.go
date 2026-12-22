package harness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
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

func (h *Harness) runScheduled(entry scheduleEntry) {
	if !h.orch.acquireSpawnSlot() {
		h.orch.sched.recordOutcome(entry.ID, "", "overloaded")
		return
	}
	defer h.orch.releaseSpawnSlot()
	req := h.scheduledLaunch(entry)
	child, err := h.createSpawnedSession(h.ctx, req)
	if err != nil {
		h.orch.sched.recordOutcome(entry.ID, "", "failed")
		return
	}
	promptText := buildSpawnPrompt(spawnPromptSpec{
		ctxMode: req.plan.ctxMode, mode: req.plan.mode, callerID: req.callerID,
		output: req.plan.output, prompt: req.plan.prompt,
	})
	handle, err := h.startRunHandle(h.ctx, child.ID, contract.Prompt{Text: promptText, Model: req.model, Effort: req.effort}, nil)
	if err != nil {
		if isHelperMode(entry.Mode) {
			_ = h.runner.DeleteSession(context.WithoutCancel(h.ctx), child.ID)
		}
		h.orch.sched.recordOutcome(entry.ID, child.ID, "failed")
		return
	}
	h.awaitScheduledOutcome(entry, child.ID, handle)
}

func (h *Harness) scheduledLaunch(entry scheduleEntry) spawnLaunch {
	ctxMode := contract.SpawnContextFresh
	caller := facts{
		workspace: entry.Workspace, model: entry.Model, effort: entry.Effort,
		spawnDepth: entry.SpawnDepth, mcpOff: slices.Clone(entry.MCPOff),
	}
	if entry.ParentSession != "" {
		if parent, err := h.facts(h.ctx, entry.ParentSession); err == nil {
			caller.cacheKey, caller.mcpOff = parent.cacheKey, parent.mcpOff
			if entry.Context == contract.SpawnContextFork {
				caller = parent
				ctxMode = contract.SpawnContextFork
			}
		} else if h.orch.sched != nil {
			// [CONCURRENCY] a delete after entry was copied gave the schedule the parent's last switches before the parent went.
			caller.mcpOff = h.orch.sched.keptMCPOff(entry)
		}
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
	}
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

func (h *Harness) listSchedulesRoute(w http.ResponseWriter, _ *http.Request) {
	items := []contract.ScheduleInfo{}
	if h.orch.sched != nil {
		items = h.orch.sched.list()
	}
	writeJSON(w, http.StatusOK, contract.ScheduleList{Schedules: items})
}

func (h *Harness) deleteScheduleRoute(w http.ResponseWriter, r *http.Request) {
	if h.orch.sched == nil {
		writeError(w, errNoSchedule)
		return
	}
	if err := h.orch.sched.cancel(r.PathValue("id")); err != nil {
		if errors.Is(err, errNoSchedule) {
			writeError(w, errNoSchedule)
			return
		}
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Harness) activeSchedules() int {
	if h.orch.sched == nil {
		return 0
	}
	return h.orch.sched.activeCount()
}

func (h *Harness) now() time.Time {
	h.orch.mu.Lock()
	clk := h.clock
	h.orch.mu.Unlock()
	if clk != nil {
		return clk()
	}
	return time.Now()
}

func (h *Harness) setClock(clk func() time.Time) {
	h.orch.mu.Lock()
	h.clock = clk
	h.orch.mu.Unlock()
}
