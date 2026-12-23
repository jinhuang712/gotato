package compaction

import (
	"cmp"
	"context"
	"math"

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

// FindSpilledIn finds the spilled result of a Tool call in the log of Record id
// alone, the latest one of that call ID.
func FindSpilledIn(ctx context.Context, log EntryLog, id string, call models.ToolCallID) (models.SpilledResult, bool, error) {
	return findSpilled(ctx, log, id, call, math.MaxUint64)
}

// ResultTool and SegmentTool are the tools of a ReadBack, whatever its
// Originals lists.
func ResultTool(r ReadBack) models.Tool  { return r.resultTool() }
func SegmentTool(r ReadBack) models.Tool { return r.segmentTool() }

// TokenRate is the rate a Cutter is told for stretch, 1 when it is not known.
func TokenRate(stretch []models.Message) float64 { return max(float64(measuredRate(stretch)), 1) }

// EffectiveBudget is the Segments' budget that p puts in force.
func (p CompactPolicy) EffectiveBudget() int { return p.inForce().budget }

// MergeAsk is what a test gives a merge beside its store, Compactor and
// budget: why it runs, and the Session's cache key.
type MergeAsk struct {
	Why      core.CompactionWhy
	CacheKey string
}

// MergeOldest merges the oldest Segments of store as a merge for ask runs. A
// budget of 0 is the one c puts in force.
func MergeOldest(ctx context.Context, store SegmentStore, c Compactor, budget int, ask MergeAsk) (MergeResult, error) {
	call := compacting{Compactor: c, store: store, limits: c.inForce(), why: cmp.Or(ask.Why, core.CompactionWhyPastBudget), cacheKey: ask.CacheKey}
	return call.mergeOldest(ctx, read(store), cmp.Or(budget, call.limits.budget))
}
