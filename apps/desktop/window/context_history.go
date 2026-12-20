package window

import (
	"strconv"
	"time"

	"github.com/jinhuang712/gotato/core"
)

// contextHistory keeps the inspection details the timeline does not show.
// The last request and the current checkpoint can differ after compaction.
type contextHistory struct {
	revision uint64
	parts    []core.ContextPart
	active   []int
	// After a checkpoint the last request is no longer the current tail.
	checkpoint bool
	compacting bool
	retained   int
	segments   map[int]contextSegment
	reasons    map[*core.Compaction]core.CompactionWhy
}

// contextSegment keeps the recap and range available after a merge or
// rewind without holding on to the rendered messages.
type contextSegment struct {
	Number   int
	From, To time.Time
	Source   core.SegmentSource
	Recap    string
	Merged   []core.MergedSegment
	Tokens   int
}

func (h *contextHistory) recordCompaction(e core.CompactionEnded) {
	h.compacting = false
	h.active, h.checkpoint, h.retained = e.Segments, true, len(e.Messages)
	if e.Compaction == nil {
		return
	}
	if h.reasons == nil {
		h.reasons = make(map[*core.Compaction]core.CompactionWhy)
	}
	h.reasons[e.Compaction] = e.Why
}

func (h *contextHistory) apply(e core.Event) {
	switch e := e.(type) {
	case core.ContextBuilt:
		h.request(e.Parts)
	case core.SessionCreated:
		h.active, h.checkpoint, h.retained = e.Segments, true, len(e.Messages)
	case core.SegmentClosed:
		if h.segments == nil {
			h.segments = make(map[int]contextSegment)
		}
		h.segments[e.Segment.Number] = summarizeSegment(e.Segment)
	case core.CompactionStarted:
		h.compacting = true
	case core.CompactionFailed:
		h.compacting = false
	case core.CompactionEnded:
		h.recordCompaction(e)
	case core.SessionRewound:
		h.active, h.checkpoint, h.retained = e.Segments, true, len(e.Messages)
	default:
		return
	}
	h.revision++
}

func summarizeSegment(s core.Segment) contextSegment {
	// The harness renders even attachments as text. Round once for the
	// entire segment, as the estimate in ContextBuilt does.
	var bytes int
	for _, message := range s.Messages {
		for _, part := range message.Parts {
			bytes += len(part.Text)
		}
	}
	return contextSegment{
		Number: s.Number, From: s.From, To: s.To, Source: s.Source,
		Recap: s.Recap, Merged: s.Merged, Tokens: estimatedTokens(bytes),
	}
}

func estimatedTokens(bytes int) int { return (bytes + bytesPerToken - 1) / bytesPerToken }

func (h *contextHistory) request(parts []core.ContextPart) {
	h.parts = parts
	h.checkpoint = false
	// Prefer the actual request estimate once the model has seen this segment.
	for _, part := range parts {
		if part.Kind == core.ContextPartKindSegment {
			n, _ := strconv.Atoi(part.Name)
			if seg, ok := h.segments[n]; ok {
				seg.Tokens = part.Tokens
				h.segments[n] = seg
			}
		}
	}
}
