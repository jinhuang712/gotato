package core

import (
	"maps"

	"github.com/jinhuang712/gotato/models"
)

// toolBatch is the Tool calls of a Turn's reply, from the commit of the reply
// on, and what came of them. outcomes holds what is known of a call by its
// index, and results what was committed. Results commit in source order, so the
// calls from len(results) on are open.
type toolBatch struct {
	calls    []models.ToolCall
	outcomes map[int]models.ToolResult
	results  []models.ToolResult
}

// ended is how each call with a committed result ended.
func (b *toolBatch) ended() []ToolOutcome {
	var ended []ToolOutcome
	for i, result := range b.results {
		call := b.calls[i]
		ended = append(ended, ToolOutcome{ToolID: call.ToolID, CallID: call.ID, Status: result.Status, Executed: result.Executed})
	}
	return ended
}

// runToolBatch runs the Tool calls of the Turn's reply: it checks them in
// source order, runs them in groups and commits their results in source order.
func (t *turn) runToolBatch() *models.RuntimeError {
	r := t.run
	// A paused Run stops before the Pre chain, which may act or ask the user.
	if _, failure := r.hold(); failure != nil {
		return failure
	}
	// Preflight is source ordered: resolve, validate, and run the Pre
	// chain before any executor starts.
	plans, failure := t.preflight(t.batch.calls)
	if failure != nil {
		return failure
	}
	t.batch.outcomes = make(map[int]models.ToolResult, len(plans))
	t.settlePreflighted(plans)
	// Results commit in source order, as soon as every call before them has
	// settled: after each group runs, and for the calls that settled at
	// preflight. So a crash loses at most the group in flight. Execution may be
	// sequential or bounded parallel. Completion Events follow actual
	// completion order; commitment stays source ordered.
	for _, group := range groupPlans(plans, int(r.s.def.limits.MaxParallelTools)) {
		if failure := t.runGroup(plans, group); failure != nil {
			return failure
		}
		if failure := t.commitResults(group[len(group)-1] + 1); failure != nil {
			return failure
		}
	}
	return t.commitResults(len(plans))
}

// settlePreflighted keeps the outcomes of the calls of plans that settled at
// preflight, and stages their ToolEnded: each ends without having started.
func (t *turn) settlePreflighted(plans []toolPlan) {
	for i, plan := range plans {
		if plan.settled {
			t.batch.outcomes[i] = plan.result
			t.run.s.stage(toolEnded(t.run.header(), plan.call, plan.result))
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
	maps.Copy(t.batch.outcomes, r.executeToolGroup(plans, group))
	return nil
}

// commitResults commits the results of the calls of the batch before end that
// are not committed yet.
func (t *turn) commitResults(end int) *models.RuntimeError {
	for i := len(t.batch.results); i < end; i++ {
		if failure := t.commitResult(t.batch.calls[i], t.batch.outcomes[i]); failure != nil {
			return failure
		}
	}
	return nil
}

// commitResult commits what the next open call of the batch came to: what the
// PostToolUse extensions make of its outcome, which see executed, blocked,
// failed and canceled ones alike, spilled when it is too large for the Model's
// context (spill).
func (t *turn) commitResult(call models.ToolCall, outcome models.ToolResult) *models.RuntimeError {
	r := t.run
	result, failure := r.s.def.extensions.afterTool(r.ctx, outcome)
	if failure != nil {
		return failure
	}
	if result, failure = t.spill(call.ToolID, result); failure != nil {
		return failure
	}
	if result, failure = r.commitToolResult(result); failure != nil {
		return failure
	}
	t.batch.results = append(t.batch.results, result.Clone())
	return r.flushDone()
}

// commitToolResult commits the Message of a Tool Result, and returns the result
// as it was committed. The Tool already ran, so a result too large for one
// Message is not a failure of the Run: it is replaced by a failed result that
// tells the Model why its output is missing.
func (r *run) commitToolResult(result models.ToolResult) (models.ToolResult, *models.RuntimeError) {
	message := r.own(toolResultMessage(result))
	failure := r.commit(message, resultCommitted(result.Status))
	if isMessageTooLarge(failure) {
		result = oversizedResult(result, messageSize(message), r.s.def.limits.MaxMessageBytes)
		failure = r.commit(toolResultMessage(result), resultCommitted(result.Status))
	}
	return result, failure
}

// resultCommitted builds the ToolResultCommitted of a result with status.
func resultCommitted(status models.ToolResultStatus) func(Header, models.Message) Event {
	return func(header Header, message models.Message) Event {
		return ToolResultCommitted{Header: header, Message: message, CallID: message.ToolResult.CallID, Status: status}
	}
}

// toolResultMessage puts a Tool Result's output in the Parts of a new Message.
func toolResultMessage(result models.ToolResult) models.Message {
	return models.Message{
		Role:       models.RoleToolResult,
		Parts:      cloneParts(result.Content),
		ToolResult: cloneToolResultMetadata(result),
	}
}
