package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// maxRepeatedRejectedBatches bounds how many consecutive identical wholly
// rejected tool-call batches a Run may commit before the Harness stops it.
// [LIVENESS] a model that keeps repeating an invalid tool call cannot burn requests without bound.
const maxRepeatedRejectedBatches = 5

// rejectedLoopPreparer stops a Run when the model repeats the exact same
// wholly rejected tool-call batch across consecutive Turns without progress.
type rejectedLoopPreparer struct{}

var _ core.TurnPreparer = rejectedLoopPreparer{}

func (rejectedLoopPreparer) PrepareTurn(_ context.Context, pending core.PendingTurn) (core.TurnPrepared, error) {
	if pending.Overflow || pending.Transcript == nil || pending.RunID == "" {
		return core.TurnPrepared{}, nil
	}
	if consecutiveRejectedBatches(pending.Transcript.Messages(), pending.RunID) >= maxRepeatedRejectedBatches {
		return core.TurnPrepared{}, models.ErrorOf(
			models.CodeLimitExceeded,
			fmt.Sprintf("stopped after %d consecutive identical rejected tool call batches", maxRepeatedRejectedBatches),
		)
	}
	return core.TurnPrepared{}, nil
}

// rejectedCallKey identifies one preflight-rejected tool call without its
// regenerated CallID.
type rejectedCallKey struct {
	toolID string
	args   string
	code   models.ErrorCode
}

// rejectedStreak tracks trailing consecutive identical rejected tool batches
// while walking backwards through a Run's committed Messages.
type rejectedStreak struct {
	target  []rejectedCallKey
	count   int
	results map[models.ToolCallID]*models.ToolResult
}

func (s *rejectedStreak) step(m models.Message) bool {
	switch m.Role {
	case models.RoleUser:
		return false
	case models.RoleNotice:
		// A tool-surface change can make a previously rejected call valid.
		return m.Notice == nil || m.Notice.Kind != "tools_offered"
	case models.RoleToolResult:
		if m.ToolResult != nil {
			s.results[m.ToolResult.CallID] = m.ToolResult
		}
		return true
	case models.RoleAssistant:
		return s.matchAssistant(m.ToolCalls)
	default:
		return true
	}
}

func (s *rejectedStreak) matchAssistant(calls []models.ToolCall) bool {
	sig, ok := rejectedBatchSignature(calls, s.results)
	clear(s.results)
	if !ok {
		return false
	}
	if s.target == nil {
		s.target, s.count = sig, 1
		return true
	}
	if !slices.Equal(s.target, sig) {
		return false
	}
	s.count++
	return true
}

// consecutiveRejectedBatches counts trailing consecutive Turns in runID whose
// tool calls were all rejected before execution with the exact same signature.
func consecutiveRejectedBatches(messages []models.Message, runID models.RunID) int {
	st := rejectedStreak{results: map[models.ToolCallID]*models.ToolResult{}}
	for _, m := range slices.Backward(messages) {
		if m.RunID != runID || !st.step(m) {
			break
		}
	}
	return st.count
}

// rejectedBatchSignature returns the canonical signature of a wholly rejected
// tool-call batch, or ok=false when the batch is empty, incomplete, or had any
// call execute or settle without a preflight rejection code.
func rejectedBatchSignature(calls []models.ToolCall, results map[models.ToolCallID]*models.ToolResult) ([]rejectedCallKey, bool) {
	if len(calls) == 0 {
		return nil, false
	}
	sig := make([]rejectedCallKey, 0, len(calls))
	for _, call := range calls {
		res, ok := results[call.ID]
		if !ok || !isPreflightRejection(res) {
			return nil, false
		}
		sig = append(sig, rejectedCallKey{
			toolID: call.ToolID,
			args:   canonicalToolArgs(call.Arguments),
			code:   res.Code,
		})
	}
	return sig, true
}

// isPreflightRejection reports whether res settled at preflight because the
// model named an unavailable tool or sent invalid arguments, without running
// the tool.
func isPreflightRejection(res *models.ToolResult) bool {
	if res == nil || res.Executed || res.Status != models.ToolResultStatusFailed {
		return false
	}
	return res.Code == models.CodeToolArgumentFailure || res.Code == models.CodeToolResolutionFailure
}

// canonicalToolArgs normalizes valid JSON arguments so equivalent key orders
// and whitespace match, while keeping malformed JSON trimmed as written.
func canonicalToolArgs(raw []byte) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || !json.Valid([]byte(trimmed)) {
		return trimmed
	}
	var v any
	if err := json.Unmarshal([]byte(trimmed), &v); err != nil {
		return trimmed
	}
	norm, err := json.Marshal(v)
	if err != nil {
		return trimmed
	}
	return string(norm)
}
