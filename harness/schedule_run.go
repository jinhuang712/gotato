package harness

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/schedule"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// scheduleSpawn keeps the spawn for the time it is to run at.
func (h *Harness) scheduleSpawn(req spawnLaunch) models.ToolResult {
	info, err := h.sched.add(&schedule.Entry{
		Kind:          req.plan.timing.Kind,
		Expr:          req.plan.timing.Expr,
		NextRunAt:     req.plan.first,
		Title:         req.plan.title,
		Prompt:        req.plan.prompt,
		Mode:          req.plan.mode,
		Context:       req.plan.ctxMode,
		Output:        req.plan.output,
		Locked:        req.plan.locked,
		ParentSession: req.callerID,
		Workspace:     req.workspace,
		Model:         req.model,
		Effort:        req.effort,
		CollabGroup:   req.group,
		SpawnDepth:    req.caller.spawnDepth,
		MCPOff:        slices.Clone(req.caller.mcpOff),
	})
	if err != nil {
		return failedToolResult("Cannot create schedule: " + err.Error())
	}
	text := fmt.Sprintf("Scheduled %s (%s %q, mode=%s). Next run at %s.",
		info.ID, info.Kind, info.Expr, info.Mode, info.NextRunAt.Format(time.RFC3339))
	return textToolResult(text, map[string]string{contract.MetaScheduleID: info.ID, contract.MetaSpawnMode: info.Mode})
}

// errNobodyToNotify refuses a tick of a schedule that reports to a Session that is
// gone.
var errNobodyToNotify = errors.New("harness: the session that the schedule reports to is gone")

// runScheduled runs one tick of a schedule, for which the caller holds a slot.
func (h *Harness) runScheduled(entry schedule.Entry) {
	childID, handle, err := h.launchScheduled(entry)
	switch {
	case err == nil:
		h.awaitScheduledOutcome(entry, childID, handle)
		return
	case errors.Is(err, errNobodyToNotify):
		// [OWNERSHIP] an Instance that keeps its schedules for itself hears of no delete made elsewhere, so the schedule is canceled here as that delete would have.
		if err := h.sched.cancel(entry.ID); err != nil && !isNotFound(err) {
			log.Printf("harness: the schedule %s of a session that is gone stays: %v", entry.ID, err)
		}
		return
	case h.isDraining():
		h.sched.giveBack(entry)
		return
	}
	h.sched.recordOutcome(entry.ID, childID, string(core.RunStatusFailed))
	// A schedule that comes again says so in the list alone; the parent of one that never comes back waits for its report.
	if entry.Kind != contract.ScheduleKindOnce || entry.Mode != contract.SpawnModeNotify || entry.ParentSession == "" {
		return
	}
	// [CONTRACT] a parent that a person stopped is not woken, nor one that cannot be read to tell.
	if stopped, stopErr := h.isHumanStopped(h.ctx, entry.ParentSession); !stopped && stopErr == nil {
		from := contract.Sender{Kind: contract.SenderHelper, ID: entry.ID, Status: contract.SpawnStatus(core.RunStatusFailed)}
		_, _ = h.sayFromAgent(h.ctx, entry.ParentSession, from, host.MessageKindSteer, "The scheduled session could not start: "+err.Error())
	}
}

// launchScheduled creates the Session of a tick and starts its Run. childID is
// empty when it cannot start, since no Session is left then.
func (h *Harness) launchScheduled(entry schedule.Entry) (childID string, handle *launchHandle, err error) {
	req, err := h.scheduledLaunch(entry)
	if err != nil {
		return "", nil, err
	}
	child, err := h.createSpawnedSession(h.ctx, req)
	if err != nil {
		return "", nil, err
	}
	// [CONCURRENCY] a delete looks for helpers again once the parent is gone, so it finds this one, or this one finds the parent gone.
	if err := h.checkNotified(entry); err != nil {
		_ = h.runner.DeleteSession(h.ctx, child.ID)
		return "", nil, err
	}
	if handle, err = h.startChild(h.ctx, child.ID, req, nil); err != nil {
		return "", nil, err
	}
	return child.ID, handle, nil
}

// checkNotified fails with errNobodyToNotify when the Session that the schedule
// reports to is gone, and as the store does when it does not tell.
func (h *Harness) checkNotified(entry schedule.Entry) error {
	if entry.Mode != contract.SpawnModeNotify || entry.ParentSession == "" {
		return nil
	}
	_, err := h.openRecord(h.ctx, entry.ParentSession)
	if isNotFound(err) {
		return errNobodyToNotify
	}
	return err
}

// scheduledLaunch is the spawn of a tick, with what its parent has now. It fails
// when that cannot be read. Once the parent is gone it takes what the entry kept,
// and fails with errNobodyToNotify for one that reports to it.
func (h *Harness) scheduledLaunch(entry schedule.Entry) (spawnLaunch, error) {
	ctxMode := contract.SpawnContextFresh
	caller := facts{
		workspace: entry.Workspace, model: entry.Model, effort: entry.Effort,
		spawnDepth: entry.SpawnDepth, mcpOff: slices.Clone(entry.MCPOff),
	}
	parent, err := h.factsNow(h.ctx, entry.ParentSession)
	switch {
	case entry.ParentSession == "":
	case isNotFound(err) && entry.Mode == contract.SpawnModeNotify:
		return spawnLaunch{}, errNobodyToNotify
	case isNotFound(err):
		// [CONCURRENCY] a delete after entry was copied gave the schedule the parent's last switches before the parent went.
		if caller.mcpOff, err = h.sched.keptMCPOff(entry); err != nil {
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
		from:      contract.Sender{Kind: contract.SenderSchedule, ID: entry.ID, Expr: entry.Expr},
		group:     entry.CollabGroup,
		caller:    caller,
		model:     entry.Model,
		effort:    entry.Effort,
		workspace: entry.Workspace,
		plan: validatedSpawn{
			title:   entry.Title,
			prompt:  entry.Prompt,
			mode:    entry.Mode,
			ctxMode: ctxMode,
			output:  entry.Output,
			locked:  entry.Locked,
		},
	}, nil
}

func (h *Harness) awaitScheduledOutcome(entry schedule.Entry, childID string, handle *launchHandle) {
	select {
	case outcome := <-handle.done:
		status, text := outcome.reply()
		h.sched.recordOutcome(entry.ID, childID, string(status))
		if entry.Mode == contract.SpawnModeNotify && entry.ParentSession != "" {
			h.deliverFound(childID, entry.ParentSession, status, text)
		}
	case <-h.ctx.Done():
	}
}
