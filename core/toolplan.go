package core

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// toolPlan is one preflighted Tool Call. Preflight is always source ordered,
// so resolution, validation, and the Pre chain stay deterministic no matter
// how the batch executes.
type toolPlan struct {
	call       models.ToolCall
	tool       models.Tool
	use        models.ToolUse
	sequential bool
	// settled marks a call that is over at preflight and never runs, with
	// result: a PreToolUse extension blocked it, or it was rejected as unknown
	// or invalid.
	settled bool
	result  models.ToolResult
}

// preflight resolves, validates, and runs the Pre chain over every Tool Call in
// source order.
func (r *run) preflight(calls []models.ToolCall) ([]toolPlan, *models.RuntimeError) {
	plans := make([]toolPlan, 0, len(calls))
	for i, call := range calls {
		r.toolCalls++
		plan := r.planCall(i, call)
		if !plan.settled {
			decision, failure := r.s.def.extensions.beforeTool(r.ctx, plan.use)
			if failure != nil {
				return nil, failure
			}
			if decision.Block {
				plan.settled, plan.result = true, blockedResult(call.ID, decision)
			}
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

// planCall resolves the Tool of call, the one at index of its batch, and
// validates its arguments. A call the Model got wrong (an unknown Tool,
// malformed or schema-invalid arguments) settles as a failed Tool Result the
// Model can read and correct; it never ends the Run.
func (r *run) planCall(index int, call models.ToolCall) toolPlan {
	entry, found := r.s.tools.registry.lookup(call.ToolID)
	if !found {
		return rejectedPlan(call, models.CodeToolResolutionFailure, r.s.unresolvedToolText(call.ToolID))
	}
	if !json.Valid(call.Arguments) {
		return rejectedPlan(call, models.CodeToolArgumentFailure, fmt.Sprintf("arguments for %s are not valid JSON", call.ToolID))
	}
	arguments := toolArguments(call.Arguments)
	if err := validateToolSchema(entry.spec.InputSchema, arguments); err != nil {
		return rejectedPlan(call, models.CodeToolArgumentFailure, fmt.Sprintf("%s: %v", call.ToolID, err))
	}
	return toolPlan{
		call:       call,
		tool:       entry.tool,
		sequential: entry.spec.Sequential,
		use: models.ToolUse{
			SessionID:   r.s.def.id,
			RunID:       r.id,
			Turn:        r.turn,
			CallID:      call.ID,
			ToolID:      call.ToolID,
			Arguments:   arguments,
			SourceIndex: uint32(index),
			Effect:      entry.spec.Effect,
		},
	}
}

// rejectedPlan settles a call the Model got wrong as a failed, unexecuted
// Tool Result that says why, after its code, in words the Model can act on.
func rejectedPlan(call models.ToolCall, code models.ErrorCode, why string) toolPlan {
	result := textResult(call.ID, models.ToolResultStatusFailed, string(code)+": "+why)
	result.Code = code
	return toolPlan{call: call, settled: true, result: result}
}

// unresolvedToolText is why a call names no Tool the Model can call. A Tool
// that exists but the Effect cap hides is said to be not allowed in this
// Session, and a Tool of a ToolSet that is unavailable now is said to be so;
// any other name is an unknown tool.
func (a *Session) unresolvedToolText(id string) string {
	registry := a.tools.registry
	if set := registry.unavailableSet(id); set != "" {
		return fmt.Sprintf("tool %q is in ToolSet %q, which is unavailable now; try again in a later Run", id, set)
	}
	if effect, capped := registry.cappedEffect(id); capped {
		if effect == models.ToolEffectUnspecified {
			effect = "unspecified, which counts as destructive"
		}
		return fmt.Sprintf("tool %q is not allowed in this Session (its effect is %s; the Session's maximum is %s); available tools: %s",
			id, effect, registry.maxEffect, a.visibleToolIDs())
	}
	unknown := fmt.Sprintf("unknown tool %q; available tools: %s", id, a.visibleToolIDs())
	if registry.reaches() {
		unknown += "; find others with pick"
	}
	return unknown
}

// visibleToolIDs lists the Tools the Model was shown this Turn, for the
// message of a call that did not resolve.
func (a *Session) visibleToolIDs() string {
	specs := a.tools.registry.visibleSpecs()
	if len(specs) == 0 {
		return "(none)"
	}
	ids := make([]string, 0, len(specs))
	for _, spec := range specs {
		ids = append(ids, spec.ID)
	}
	slices.Sort(ids)
	return strings.Join(ids, ", ")
}

// groupPlans splits a batch into execution groups. A Tool declared Sequential
// runs alone; consecutive parallel Tools share a group of at most workers. A
// plan settled at preflight is in no group. The groups hold plan indexes.
func groupPlans(plans []toolPlan, workers int) [][]int {
	var groups [][]int
	var current []int
	flush := func() {
		if len(current) > 0 {
			groups = append(groups, current)
			current = nil
		}
	}
	for i, plan := range plans {
		if plan.settled {
			continue
		}
		if plan.sequential {
			flush()
		}
		current = append(current, i)
		if plan.sequential || len(current) >= workers {
			flush()
		}
	}
	flush()
	return groups
}
