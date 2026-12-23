package core

import (
	"maps"

	"github.com/jinhuang712/gotato/models"
)

// RunStatus is how a Run stands: running, or how it ended.
type RunStatus string

// The statuses of a Run. Every status but RunStatusRunning is final.
const (
	RunStatusRunning          RunStatus = "running"
	RunStatusCompleted        RunStatus = "completed"
	RunStatusCanceled         RunStatus = "canceled"
	RunStatusDeadlineExceeded RunStatus = "deadline_exceeded"
	RunStatusFailed           RunStatus = "failed"
)

// RunMetrics counts what a Run did.
type RunMetrics struct {
	ElapsedMS      float64 `json:"elapsed_ms"`
	Turns          uint32  `json:"turns"`
	ToolCalls      uint32  `json:"tool_calls"`
	TextBytes      uint64  `json:"text_bytes"`
	ReasoningBytes uint64  `json:"reasoning_bytes"`
}

// RunResult is the settled result of a Run: its status, its final Message and
// its total Usage. Error is set when the Run did not complete.
type RunResult struct {
	RunID        models.RunID         `json:"run_id"`
	Status       RunStatus            `json:"status"`
	FinalMessage *models.Message      `json:"final_message,omitempty"`
	Usage        models.Usage         `json:"usage,omitzero"`
	Metrics      RunMetrics           `json:"metrics"`
	Error        *models.RuntimeError `json:"error,omitempty"`
}

// Clone returns a deep copy of r: its FinalMessage and Error are not shared
// with r.
func (r RunResult) Clone() RunResult {
	out := r
	if r.FinalMessage != nil {
		m := r.FinalMessage.Clone()
		out.FinalMessage = &m
	}
	if r.Error != nil {
		e := *r.Error
		e.Details = maps.Clone(r.Error.Details)
		out.Error = &e
	}
	return out
}

func addUsage(total, current models.Usage) models.Usage {
	total.InputTokens += current.InputTokens
	total.OutputTokens += current.OutputTokens
	total.TotalTokens += current.TotalTokens
	total.CacheReadTokens += current.CacheReadTokens
	total.CacheWriteTokens += current.CacheWriteTokens
	return total
}
