package record

import (
	"context"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/models"
)

// The names below left the public API; the external tests reach them here.

var (
	FromEntries = fromEntries
	LayerOf     = layerOf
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

	// NewNotice is the core's notice Message, which record's tests build as
	// the host does.
	NewNotice = hostlink.NewNotice.(func(models.NoticeSource, string, string) models.Message)
)

// CloseWithoutCheckpoint is Record.closeSegment.
func (s *Record) CloseWithoutCheckpoint(segment core.Segment) (core.Segment, error) {
	return s.closeSegment(segment)
}

// CheckpointSegments is Record.checkpointSegments.
func (s *Record) CheckpointSegments(why core.CompactionWhy, numbers []int, tail []models.Message, compaction *core.Compaction) error {
	return s.checkpointSegments(why, numbers, tail, compaction)
}

// FindSpilled finds the spilled result of a Tool call in the log of Record id
// alone, the latest one of that call ID.
func FindSpilled(ctx context.Context, log EntryLog, id string, call models.ToolCallID) (models.SpilledResult, bool, error) {
	return findSpilled(ctx, log, id, call, 0)
}

// StartLog turns r's log on, as storing r does.
func StartLog(r *Record) { r.startLog() }

// TakePending returns r's pending Entries and marks them stored.
func TakePending(r *Record) []Entry {
	entries, _, _, err := r.takePending()
	if err != nil {
		panic(err)
	}
	if len(entries) > 0 {
		r.stored(entries[len(entries)-1].Seq)
	}
	return entries
}

// ChangeContextInPlace changes the first Part of the first Message of r's
// Context in place, and returns what the first Message of Segment number reads
// after that. ok is false when r holds no such Message or Segment.
func ChangeContextInPlace(r *Record, number int) (segmentText string, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.messages) == 0 || len(r.closed[number].Messages) == 0 {
		return "", false
	}
	r.messages[0].Parts[0].Text = "changed in place"
	return models.TextOf(r.closed[number].Messages[0]), true
}

// DefaultEventLimit is the number of Events a Record keeps in memory.
const DefaultEventLimit = defaultEventLimit

// WithEventLimit bounds the Events kept in memory. Zero keeps
// DefaultEventLimit; a negative value keeps none.
func WithEventLimit(limit int) Option {
	return func(s *Record) {
		if limit == 0 {
			limit = defaultEventLimit
		}
		s.eventLimit = limit
	}
}

// WithRecordClock overrides the Record's clock.
func WithRecordClock(now func() time.Time) Option {
	return func(s *Record) { s.now = now }
}

// Checkpoint is Record.checkpoint.
func (s *Record) Checkpoint(why core.CompactionWhy, messages []models.Message, compaction *core.Compaction) {
	s.checkpoint(why, messages, compaction)
}

// NotRunToolResult is notRunToolResult.
const NotRunToolResult = notRunToolResult

// ResultTool and SegmentTool are the tools of a ReadBack, whatever its
// Originals lists.
func ResultTool(r ReadBack) models.Tool  { return r.resultTool() }
func SegmentTool(r ReadBack) models.Tool { return r.segmentTool() }

// EffectiveBudget is CompactPolicy.effectiveBudget.
func (p CompactPolicy) EffectiveBudget() int { return p.effectiveBudget() }
