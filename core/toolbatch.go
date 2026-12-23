package core

import (
	"maps"

	"github.com/jinhuang712/gotato/models"
)

// openBatch is the Tool batch of a committed assistant Message whose calls do
// not all have a committed result yet. Results commit in source order, so the
// calls from next on are the open ones. outcomes holds what is known of them
// by source index.
type openBatch struct {
	calls    []models.ToolCall
	next     int
	outcomes map[int]models.ToolResult
}

// settledBatch is what the Tool calls of a Turn came to, in source order: an
// outcome of each for the Turn's Event, and the results as committed.
type settledBatch struct {
	outcomes []ToolOutcome
	results  []models.ToolResult
}

// runToolBatch runs the Tool calls of the Turn's reply: it checks them in
// source order, runs them in groups and commits their results in source order.
func (t *turn) runToolBatch() (settled settledBatch, failure *models.RuntimeError) {
	r := t.run
	// A paused Run stops before the Pre chain, which may act or ask the user.
	if _, failure := r.hold(); failure != nil {
		return settledBatch{}, failure
	}
	// Preflight is source ordered: resolve, validate, and run the Pre
	// chain before any executor starts.
	plans, failure := r.preflight(r.batch.calls)
	if failure != nil {
		return settledBatch{}, failure
	}
	r.batch.outcomes = make(map[int]models.ToolResult, len(plans))
	r.settlePreflighted(plans)
	// Results commit in source order, as soon as every call before them
	// has settled: after each group runs, and for the calls that settled at
	// preflight. So a crash loses at most the group in flight.
	// Execution may be sequential or bounded parallel. Completion Events
	// follow actual completion order; commitment stays source ordered.
	for _, group := range groupPlans(plans, int(r.s.def.limits.MaxParallelTools)) {
		if failure := t.runGroup(plans, group); failure != nil {
			return settledBatch{}, failure
		}
		if failure := r.commitResults(&settled, group[len(group)-1]+1); failure != nil {
			return settledBatch{}, failure
		}
	}
	if failure := r.commitResults(&settled, len(plans)); failure != nil {
		return settledBatch{}, failure
	}
	r.batch = openBatch{}
	return settled, nil
}

// settlePreflighted keeps the outcomes of the calls of plans that settled at
// preflight, and stages their ToolEnded: each ends without having started.
func (r *run) settlePreflighted(plans []toolPlan) {
	for i, plan := range plans {
		if plan.settled {
			r.batch.outcomes[i] = plan.result
			r.s.stage(toolEnded(r.header(), plan.call, plan.result))
		}
	}
}

// toolEnded is the ToolEnded of a call that came to result.
func toolEnded(header Header, call models.ToolCall, result models.ToolResult) ToolEnded {
	return ToolEnded{Header: header, CallID: call.ID, ToolID: call.ToolID, Status: result.Status, Code: result.Code, Executed: result.Executed}
}

// runGroup runs one group of the calls of plans, once the Run is not paused,
// and keeps their outcomes.
func (t *turn) runGroup(plans []toolPlan, group []int) *models.RuntimeError {
	r := t.run
	if _, failure := r.hold(); failure != nil {
		return failure
	}
	// The calls are written before they run, so a crash during them
	// leaves calls that are known to have started.
	for _, index := range group {
		call := plans[index].call
		r.s.stage(ToolStarted{Header: r.header(), MessageID: t.assistant.ID, CallID: call.ID, ToolID: call.ToolID})
	}
	if failure := r.flush(); failure != nil {
		return failure
	}
	// A canceled group still reports what it knows, so the closing
	// results of the failed Run keep Executed true for started Tools.
	maps.Copy(r.batch.outcomes, r.executeToolGroup(plans, group))
	return nil
}

// commitResults commits the results of the calls of the batch before end that
// are not committed yet, and adds what each came to to settled.
func (r *run) commitResults(settled *settledBatch, end int) *models.RuntimeError {
	for r.batch.next < end {
		call := r.batch.calls[r.batch.next]
		result, failure := r.commitResult(call, r.batch.outcomes[r.batch.next])
		if failure != nil {
			return failure
		}
		settled.results = append(settled.results, result.Clone())
		settled.outcomes = append(settled.outcomes, ToolOutcome{ToolID: call.ToolID, CallID: call.ID, Status: result.Status, Executed: result.Executed})
	}
	return nil
}

// commitResult commits what the next open call of the batch came to: what the
// PostToolUse extensions make of its outcome, which see executed, blocked,
// failed and canceled ones alike, spilled when it is too large for the Model's
// context (spill). It returns the result as it was committed.
func (r *run) commitResult(call models.ToolCall, outcome models.ToolResult) (models.ToolResult, *models.RuntimeError) {
	result, failure := r.s.def.extensions.afterTool(r.ctx, outcome)
	if failure != nil {
		return models.ToolResult{}, failure
	}
	if result, failure = r.spill(call.ToolID, result); failure != nil {
		return models.ToolResult{}, failure
	}
	message, result, failure := r.s.history.commitToolResult(r.s.def.limits, toolResultMessage(r.id, result), result)
	if failure != nil {
		return models.ToolResult{}, failure
	}
	r.batch.next++
	r.s.stage(ToolResultCommitted{Header: r.header(), Message: message.Clone(), CallID: call.ID, Status: result.Status})
	return result, r.flushDone()
}

// toolResultMessage puts a Tool Result's output in the Parts of a new Message.
func toolResultMessage(runID models.RunID, result models.ToolResult) models.Message {
	return models.Message{
		ID:         models.MessageID(nextID("message")),
		RunID:      runID,
		Role:       models.RoleToolResult,
		Parts:      cloneParts(result.Content),
		ToolResult: cloneToolResultMetadata(result),
	}
}
