package record

import (
	"maps"
)

// Info returns the listing view without copying Messages or Events.
func (s *Record) Info() Info {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.infoLocked()
}

// infoLocked is the listing columns: what a store may index, and nothing that
// a rebuild reads.
func (s *Record) infoLocked() Info {
	info := Info{
		ID:        s.id,
		ParentID:  s.parentID,
		CreatedAt: s.createdAt,
		UpdatedAt: s.updatedAt,
		Messages:  len(s.messages),
		Runs:      s.totals.count(),
		Usage:     s.totals.usage,
		Metadata:  maps.Clone(s.metadata),
	}
	// A clone holds the Runs of the Session it was copied from, which ended
	// before it was made.
	own := !s.totals.ended.EndedAt.IsZero() && !s.totals.ended.EndedAt.Before(s.createdAt)
	if own && s.totals.running == "" && s.totals.ended.EndedAt.Equal(s.totals.lastRunEnd) {
		run := s.totals.ended
		info.LastRun, info.LastReply = &run, s.totals.endedReply
	}
	return info
}
