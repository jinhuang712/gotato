package host

import (
	"context"

	"github.com/jinhuang712/gotato/models"
)

// Rewind takes a Session back to where it stood before an earlier user
// Message, so the next Run goes on from there: the model is sent what it was
// sent then, also when a compaction has closed that Message since. The Session
// stays the same one. What came after that point is left behind: it stays in
// the Record, no model is sent it, and a session_rewound Event says where it
// begins. Fork makes a second Session instead.
//
// before names the Message that started a Run. One that a Run took while it
// went (Send) is refused with invalid_argument, and so is a Message the
// Session's log does not hold, such as one a fork inherited.
//
// The Session's metadata, its Agent among them, its usage and its count of Runs
// stay as they are. A notice that waited for a Run left behind waits again, and
// one queued since that no Run took is dropped (message_dropped, why "rewound").
// What a Tool did outside the Session is not undone.
//
// It runs under the Session lock, claimed as this Runner's Instance, as Compact
// does: a Run of this Runner is waited for or the call refused with busy, as
// the queue policy says, and a draining Runner refuses it with ErrDraining.
func (r *Runner) Rewind(ctx context.Context, sessionID string, before models.MessageID) error {
	if r.Draining() {
		return ErrDraining
	}
	return r.withSessionLock(ctx, sessionID, func() error {
		return r.rewindLocked(ctx, sessionID, before)
	})
}

// rewindLocked is Rewind under the Session lock: it claims the Session, takes
// its Record back, releases it, and keeps it warm when its Agent is known.
func (r *Runner) rewindLocked(ctx context.Context, sessionID string, before models.MessageID) error {
	writer, early, _, err := r.acquire(ctx, sessionID)
	if err != nil {
		return err
	}
	s := writer.Record()
	agentName, _ := s.Get(metaAgent)
	r.publishOpened(writer, early, agentName)
	entries, err := r.store.Records.Log(ctx, sessionID, 0, 0)
	if err != nil {
		err = storeFailureOf(ctx, err)
	} else {
		err = rewindRecord(s, entries, before)
	}
	if releaseErr := r.releaseWriter(ctx, writer); releaseErr != nil {
		return releaseErr
	}
	if spec, unknown := r.agentOf(ctx, s); unknown == nil {
		r.keepWarm(writer, spec)
	}
	return err
}
