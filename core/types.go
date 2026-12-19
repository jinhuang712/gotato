package core

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"maps"
	"strings"
	"sync/atomic"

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

// nextID returns "<prefix>-<8 hex process nonce>-<counter hex>". The nonce is
// drawn once per process from crypto/rand, so IDs stay unique across
// restarts and across processes that share one Session store, while the
// hyphen-separated counter keeps them ordered, cheap, and visually distinct
// within a process.
func nextID(prefix string) string {
	id := globalID.Add(1)
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], id)
	return prefix + "-" + processNonce + "-" + strings.TrimLeft(hex.EncodeToString(buf[:]), "0")
}

var globalID atomic.Uint64

var processNonce = func() string {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		panic("gotato: crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(buf[:])
}()

func addUsage(total, current models.Usage) models.Usage {
	total.InputTokens += current.InputTokens
	total.OutputTokens += current.OutputTokens
	total.TotalTokens += current.TotalTokens
	total.CacheReadTokens += current.CacheReadTokens
	total.CacheWriteTokens += current.CacheWriteTokens
	return total
}
