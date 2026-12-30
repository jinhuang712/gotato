package record

import (
	"context"

	"github.com/jinhuang712/gotato/core"
)

// The functions of this file are how a writer drives a Record: the store
// package's Writer is their caller, through internal/recordlink (handover.go),
// and each takes the Record's lock. A Record holds what it needs to be saved
// (its journal, its Claim, its Header) and knows nothing of where it is saved
// to; the writer does the writing, and tells the Record what the store now
// holds.

// startWriting readies a Record that was never stored for its first write: it
// gives it a journal, so that the Record's state is its first Event
// (session_created, a Checkpoint), and claims the Record for instance as a new
// Session. A clone has its log already, and the Claim goes after it. The Record
// is busy until release. write is how the writer writes what is queued.
func startWriting(s *Record, instance string, write func(context.Context)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.journal == nil {
		s.log.claim = Claim{}
		s.startLog(instance)
	} else {
		// The Claims a clone copied are part of its log, so its own takes the next Epoch.
		s.log.claim.Instance = ""
	}
	s.journal.write = write
	s.claimFor(instance, core.ClaimWhyNewSession)
}

// takeOver claims the Record for instance, and settles what the last writer
// left. The Record is one that was loaded, which gets its journal here, or one
// that its writer released and kept in memory, which can hold messages that no
// Run is left to take (stillWaiting) and nothing else to settle.
//
// The Session is busy from this write on, so another Instance waits instead of
// claiming it before this writer's Run has started. A writer that holds the
// Claim already writes it again: it takes the next position too, so when
// another Instance claims the Record at the same moment, exactly one of the
// two writes lands, and the other sees a conflict before it calls the model.
// write is how the writer writes what is queued.
func takeOver(s *Record, instance string, why core.ClaimWhy, write func(context.Context)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.journal == nil {
		s.journal = &journal{}
	}
	s.journal.write = write
	s.claimFor(instance, why)
	s.settle(writerGone())
}

// release queues a session_released Event, so that the Session is no longer
// busy: another Instance may then claim it without waiting. A Record that is
// not busy queues nothing.
func release(s *Record) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.log.busy {
		s.log.busy = false
		s.queue(core.SessionReleased{Header: s.header(), Instance: s.log.claim.Instance, Epoch: s.log.claim.Epoch})
	}
}
