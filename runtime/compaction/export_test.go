package compaction

import (
	"context"

	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/models"
)

// The names below left the public API; the external tests reach them here.

var (
	ReadSpilled = readSpilled

	ValidateRecap = validateRecap

	MergeDigest            = mergeDigest
	MergeOldest            = mergeOldest
	SegmentsBudget         = segmentsBudget
	TokenRate              = tokenRate
	MergeRecapAsk          = mergeRecapAsk
	MergeRecapModelRequest = mergeRecapModelRequest
	LastTurnStart          = lastTurnStart
	CloneAll               = cloneAll
	CloneSegments          = cloneSegments
	TaggedPart             = taggedPart
	NumberAttr             = numberAttr
	EstimateTokens         = estimateTokens

	// NewNotice is the core's notice Message, which compaction's tests build
	// as the host does.
	NewNotice = hostlink.NewNotice.(func(models.NoticeSource, string, string) models.Message)
)

// FindSpilled finds the spilled result of a Tool call in the log of Record id
// alone, the latest one of that call ID.
func FindSpilled(ctx context.Context, log EntryLog, id string, call models.ToolCallID) (models.SpilledResult, bool, error) {
	return findSpilled(ctx, log, id, call, 0)
}

// ResultTool and SegmentTool are the tools of a ReadBack, whatever its
// Originals lists.
func ResultTool(r ReadBack) models.Tool  { return r.resultTool() }
func SegmentTool(r ReadBack) models.Tool { return r.segmentTool() }

// EffectiveBudget is CompactPolicy.effectiveBudget.
func (p CompactPolicy) EffectiveBudget() int { return p.effectiveBudget() }
