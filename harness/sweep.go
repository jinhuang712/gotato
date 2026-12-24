package harness

import (
	"context"
	"log"
	"time"
)

// scratchMaxAge is how long an untouched Scratchpad stays on disk before
// sweeping removes it.
const scratchMaxAge = 30 * 24 * time.Hour

// scheduleSweeps has the folders of Sessions that are gone removed, beside the
// caller.
func (h *Harness) scheduleSweeps() {
	h.fileSweeper.trigger(&h.letters, func() { h.sweepFiles(h.ctx) })
	if h.cfg.SweepScratch != nil {
		h.scratchSweeper.trigger(&h.letters, func() { h.sweepScratch(h.ctx) })
	}
}

// sweepFiles asks the AttachmentStore to remove folders no Session uses.
func (h *Harness) sweepFiles(ctx context.Context) {
	err := h.cfg.Attachments.Sweep(ctx, func() (map[string]bool, error) {
		return h.filesInUse(ctx)
	})
	if err != nil {
		log.Printf("harness: sweep attachments: %v", err)
	}
}

// sweepScratch removes orphan Scratchpads of deleted Sessions and stale
// Scratchpads untouched for longer than scratchMaxAge.
func (h *Harness) sweepScratch(ctx context.Context) {
	if h.cfg.SweepScratch == nil {
		return
	}
	err := h.cfg.SweepScratch(func() (map[string]bool, map[string]bool, error) {
		return h.scratchSessions(ctx)
	}, scratchMaxAge)
	if err != nil {
		log.Printf("harness: sweep scratchpads: %v", err)
	}
}

// filesInUse returns the folders of kept files that the stored Sessions use.
func (h *Harness) filesInUse(ctx context.Context) (map[string]bool, error) {
	infos, err := h.allSessionsForSweep(ctx)
	if err != nil {
		return nil, err
	}
	used := make(map[string]bool, len(infos))
	for _, info := range infos {
		used[h.factsOfInfo(info).filesOf(info.ID)] = true
	}
	return used, nil
}

// scratchSessions returns all existing Session IDs and those with a Run in
// flight, so Scratchpad sweeping removes only orphans or idle stale folders.
func (h *Harness) scratchSessions(ctx context.Context) (keep, active map[string]bool, err error) {
	infos, err := h.allSessionsForSweep(ctx)
	if err != nil {
		return nil, nil, err
	}
	keep = make(map[string]bool, len(infos))
	for _, info := range infos {
		keep[info.ID] = true
	}
	active = map[string]bool{}
	for _, id := range h.sessions.admittedIDs() {
		active[id] = true
	}
	return keep, active, nil
}
