package host

import (
	"context"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/models"
)

// RewindRequest says where Rewind takes a Session back to.
type RewindRequest struct {
	SessionID string
	// Before is the user Message to go back to: the Session stands as it did
	// before it. It names a Message that started a Run. One that a Run took
	// while it went (Send) is refused with invalid_argument, and so is a
	// Message the Session's log does not hold, such as one a fork inherited.
	Before models.MessageID
	// After is a user Message as Before is, set in its place: the Session
	// stands as it did once the Run that Message started had ended, before
	// another Run followed or the Session went back. So a Session that went
	// back goes on again from the end of a part it left behind.
	After models.MessageID
	// DropNotices are the kinds of notice that do not wait again, for a
	// caller that writes them anew for the Run to come.
	DropNotices []string
}

// point is where request goes back to.
func (request RewindRequest) point() (hostlink.RewindPoint, error) {
	if (request.Before == "") == (request.After == "") {
		// [CONTRACT] a rewind names exactly one point: Before or After.
		return hostlink.RewindPoint{}, models.ErrorOf(models.CodeInvalidArgument, "host: rewind takes one of Before and After")
	}
	if request.After != "" {
		return hostlink.RewindPoint{MessageID: string(request.After), After: true}, nil
	}
	return hostlink.RewindPoint{MessageID: string(request.Before)}, nil
}

// Rewind takes a Session back to where it stood before an earlier user Message,
// or after the Run that one started, so the next Run goes on from there: the
// model is sent what it was sent then, also when a compaction has closed that
// Message since. The Session stays the same one. What came after that point is
// left behind: it stays in the Record, no model is sent it, and a
// session_rewound Event says where it begins, which Rewind returns. Fork makes
// a second Session instead.
//
// The Session's metadata, its Agent among them, its usage and its count of Runs
// stay as they are. A notice that waited for a Run left behind waits again, and
// one queued since that no Run took is dropped (message_dropped, why "rewound").
// What a Tool did outside the Session is not undone.
//
// It runs under the Session lock, claimed as this Runner's Instance, as Compact
// does: a Run of this Runner is waited for or the call refused with busy, as
// the queue policy says, and a draining Runner refuses it with ErrDraining.
func (r *Runner) Rewind(ctx context.Context, request RewindRequest) (core.SessionRewound, error) {
	if r.Draining() {
		return core.SessionRewound{}, ErrDraining
	}
	point, err := request.point()
	if err != nil {
		return core.SessionRewound{}, err
	}
	var rewound core.SessionRewound
	err = r.withClaim(ctx, request.SessionID, r.bounds.Queue, func(c *claimed) error {
		entries, err := r.store.Records.Log(ctx, request.SessionID, 0, 0)
		if err != nil {
			return storeFailureOf(ctx, err)
		}
		rewound, err = rewindRecord(c.writer.Record(), entries, point, request.DropNotices)
		return err
	})
	if err != nil {
		return core.SessionRewound{}, err
	}
	return rewound, nil
}
