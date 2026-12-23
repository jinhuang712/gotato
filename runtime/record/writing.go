package record

import (
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// The functions of this file are how a writer drives a Record and rebuilds
// one: the store package's Writer is their caller, through
// internal/recordlink (recordlink.go). A Record holds what it needs to be
// saved (its pending Entries, its Claim, its Header) and knows nothing of
// where it is saved to; the writer does the writing, and tells the Record what
// the store now holds.

// startWriting readies a Record that was never stored for its first write: it
// turns the log on, so that the Record's state is its first Event
// (session_created, a Checkpoint), and claims the Record for instance as a new
// Session. A clone has its log already, and the Claim goes after it. The Record
// is busy until release.
func (s *Record) startWriting(instance string) {
	s.mu.Lock()
	s.log.instance = instance
	cloned := len(s.log.copied) > 0
	if cloned {
		// The copied Claims are part of its log, so its own takes the next Epoch.
		s.log.claim = Claim{Epoch: s.log.claim.Epoch}
	} else {
		s.log.claim = Claim{}
	}
	s.mu.Unlock()
	if !cloned {
		s.startLog()
	}
	s.claimFor(instance, core.ClaimWhyNewSession)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.log.busy = true
}

// attach makes the Record instance's, with its log on, and returns who held
// the Claim, whether that holder was using the Session (busy, or a Run not
// ended), and the Run that started and never ended, if any.
func (s *Record) attach(instance string) (holder Claim, busy bool, running models.RunID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.log.instance = instance
	s.log.on = true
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
func (s *Record) takeOver(instance string, why core.ClaimWhy, running models.RunID) {
	s.mu.Lock()
	s.log.busy = true
	s.mu.Unlock()
	s.claimFor(instance, why)
	// A reply that was streaming when the last writer stopped is kept as the
	// Cut-off reply it had reached, as a fact, so every later load has it.
	s.mu.Lock()
	for _, message := range s.replay.cutOff {
		s.tellCutOff(message)
	}
	s.replay.cutOff = nil
	s.mu.Unlock()
	if running != "" {
		// A message the dead writer accepted as queued, and did not commit,
		// is gone with it: say so before the Run ends.
		s.mu.Lock()
		s.dropQueued(core.DropWhyWriterGone)
		s.mu.Unlock()
		s.interruptRun(running)
	}
}

// tellCutOff writes cut, the Cut-off reply the last writer left, as a fact, and
// after it the notice that tells the model the reply stops there: the model is
// sent a Cut-off reply only with that notice (core.ForModel). The caller holds
// the lock.
func (s *Record) tellCutOff(cut models.Message) {
	if !s.log.on {
		return
	}
	const cause = "interrupted"
	written := s.number(core.ReplyCutOff{Header: s.header(), Message: cut.Clone(), Cause: cause})
	notice, told := cutOffNotice(cut, cause, false)
	if !told {
		return
	}
	notice.ID = cut.ID + "-cut-off"
	notice.Notice.CausedBy = written.Head().Number
	at := slices.IndexFunc(s.messages, func(m models.Message) bool { return m.ID == cut.ID })
	s.messages = slices.Insert(s.messages, at+1, notice)
	s.number(core.NoticeCommitted{Header: s.header(), Message: notice.Clone()})
}

// reclaim claims the Record again for another Run, by the Instance that
// holds it, with the same Epoch, and marks it busy until release. A writer
// that released the Record and kept it in memory (a warm copy) does it.
func (s *Record) reclaim() {
	s.mu.Lock()
	s.log.busy = true
	instance := s.log.instance
	s.mu.Unlock()
	s.claimFor(instance, core.ClaimWhyIdle)
}

// release queues a session_released Event, so that the Session is no longer
// busy: another Instance may then claim it without waiting. A Record that is
// not busy queues nothing.
func (s *Record) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.log.busy {
		s.log.busy = false
		s.emit(core.SessionReleased{Header: s.header(), Instance: s.log.claim.Instance, Epoch: s.log.claim.Epoch})
	}
}

// view rebuilds a Record from its whole log, for reading only: its facts, every
// Run record, and its Events. The Entries must start at a Checkpoint
// and be in Seq order. A Record that view returns keeps no pending Events, so
// it is never written.
func view(entries []Entry) (*Record, error) {
	r, err := fromEntries(entries)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.log.on = false
	r.mu.Unlock()
	return r, nil
}

// fromLoaded rebuilds a Record from one load of it: its facts from the last
// Checkpoint on, which hold the Runs, the usage, the notices and the Claim as
// well as the Messages. A Run that started and never ended left the parts of
// the reply that was streaming, which become a Cut-off reply, so a crash loses
// at most the last part. It all comes from the one read, so there is nothing
// for it to disagree with.
func fromLoaded(loaded Loaded) (*Record, error) {
	r, err := rebuildRecord(loaded.Entries, false, loaded.Segments)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.log.head = loaded.Seq
	r.log.last = loaded.Seq
	// A load that starts at a compaction_ended Checkpoint has not read
	// session_created: what it held comes from the Header.
	if r.createdAt.IsZero() {
		r.createdAt = loaded.Header.Info.CreatedAt
	}
	if r.parentID == "" {
		r.parentID = loaded.Header.Info.ParentID
	}
	if r.epoch == "" {
		r.epoch = loaded.Header.Epoch
	}
	if last := loaded.Header.Info.LastRun; last != nil && last.EndedAt.Equal(r.totals.lastRunEnd) {
		r.totals.ended, r.totals.endedReply = *last, loaded.Header.Info.LastReply
	}
	r.log.on = false
	r.replay.retainRead = true
	return r, nil
}
