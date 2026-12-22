package compaction

import (
	"context"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/models"
)

// The names below left the public API; the external tests reach them here.

var (
	ReadSpilled = readSpilled

	ValidateRecap = validateRecap

	MergeDigest            = mergeDigest
	SegmentIndex           = segmentIndex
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
	RenderOriginals        = renderOriginals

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

// MergeAsk is what a test gives a merge beside its store, Compactor and
// budget: why it runs, and the Session's cache key.
type MergeAsk struct {
	Why      core.CompactionWhy
	CacheKey string
}

// MergeOldest merges the oldest Segments of store as a merge for ask runs.
func MergeOldest(ctx context.Context, store SegmentStore, c Compactor, budget int, ask MergeAsk) (MergeResult, error) {
	return merging{store: store, c: c, why: ask.Why, cacheKey: ask.CacheKey}.oldest(ctx, budget)
}
