package record

import (
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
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
// is busy until release.
func startWriting(s *Record, instance string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.journal == nil {
		s.log.claim = Claim{}
		s.startLog(instance)
	} else {
		// The Claims a clone copied are part of its log, so its own takes the next Epoch.
		s.log.claim.Instance = ""
	}
	s.claimFor(instance, core.ClaimWhyNewSession)
}

// attach makes the Record instance's, with a journal, and returns who held the
// Claim, whether that holder was using the Session (busy, or a Run not ended),
// and the Run that started and never ended, if any.
func attach(s *Record, instance string) (holder Claim, busy bool, running models.RunID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.journal = &journal{instance: instance}
	return s.log.claim, s.log.busy || s.totals.running != "", s.totals.running
}

// takeOver claims the Record for instance, and settles what the last writer
// left: the Cut-off replies and the Run that never ended (running, from
// attach).
//
// The Session is busy from this write on, so another Instance waits instead of
// claiming it before this writer's Run has started. A writer that holds the
// Claim already writes it again: it takes the next position too, so when
// another Instance claims the Record at the same moment, exactly one of the
// two writes lands, and the other sees a conflict before it calls the model.
func takeOver(s *Record, instance string, why core.ClaimWhy, running models.RunID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.claimFor(instance, why)
	// A reply that was streaming when the last writer stopped is kept as the
	// Cut-off reply it had reached, as a fact, so every later load has it.
	for _, message := range s.left.cutOff {
		s.tellCutOff(message)
	}
	s.left.cutOff = nil
	if running != "" {
		// A message the dead writer accepted as queued, and did not commit,
		// is gone with it: say so before the Run ends.
		s.dropQueued(core.DropWhyWriterGone)
		s.interruptRun(running)
	}
}

// reclaim claims the Record again for another Run, by the Instance that
// holds it, with the same Epoch, and marks it busy until release. A writer
// that released the Record and kept it in memory (a warm copy) does it.
func reclaim(s *Record) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.claimFor(s.journal.instance, core.ClaimWhyIdle)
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
