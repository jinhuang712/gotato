package host

import (
	"context"

	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// ForkRequest says what Fork starts a new Session from.
type ForkRequest struct {
	// SessionID is the Session to fork.
	SessionID string
	// NewID is the ID of the new Session. Empty generates one. An ID that is
	// taken fails with ErrSessionExists: a fork never overwrites a Session.
	NewID string
	// Before is a user Message that started a Run: the new Session stands as
	// this one did before it. Empty means as it stands now. A Message that
	// Rewind refuses is refused here too. Mutually exclusive with At.
	Before models.MessageID
	// At is the Entry number (Event.Head().Number) of the parent's log to fork
	// at, inclusive: the new Session keeps Entries 1..At. Zero means as the
	// Session stands now (or Before when set). Mutually exclusive with Before.
	// When At lands in the middle of a Run, a Clone settles that Run as
	// interrupted (keeping any streaming reply as a Cut-off reply) so the fork
	// starts idle and ready for its next Run.
	At uint64
	// Clone copies the history into the new Session, so the two share nothing:
	// either can be deleted, and the new one goes back to a Message of the
	// history as the old one does. Without it the new Session starts with the
	// Context alone, writes one Entry for it, and reads the originals of its
	// Segments and its large results from the Session it was forked from,
	// which must outlive it: that is for short work beside a Session, such as
	// another Agent's. A clone of a Session with a Run in flight is refused
	// with busy, unless Before or At names where to cut.
	Clone bool
	// DropNotices are the kinds of waiting notice a clone starts without, as
	// RewindRequest's are. A fork that is no clone starts with none.
	DropNotices []string
	// Metadata is set in the new Session over what it inherits; an empty value
	// deletes its key. A key under ReservedPrefix fails the request with
	// ErrReservedKey, before anything is written.
	Metadata map[string]string
}

// validate refuses a request that breaks a contract, before anything is read.
func (request ForkRequest) validate() error {
	if request.Before != "" && request.At != 0 {
		// [CONTRACT] a fork names at most one cut point: Before or At.
		return models.ErrorOf(models.CodeInvalidArgument, "host: fork takes Before or At, not both")
	}
	return refuseReserved(request.Metadata)
}

// Fork creates a new Session from another one, and returns its listing
// columns. It writes the store and activates nothing, so a draining Runner
// forks too. From then on they are two Sessions; Rewind takes one back instead.
func (r *Runner) Fork(ctx context.Context, request ForkRequest) (record.Info, error) {
	if err := request.validate(); err != nil {
		return record.Info{}, err
	}
	entries, err := r.store.Records.Log(ctx, request.SessionID, 0, 0)
	if err != nil {
		return record.Info{}, storeFailureOf(ctx, err)
	}
	parent, err := viewRecord(entries)
	if err != nil {
		return record.Info{}, err
	}
	child, err := forkOf(parent, entries, request)
	if err != nil {
		return record.Info{}, err
	}
	setAll(child, request.Metadata)
	// The child starts with its parent's history, so it keeps its parent's
	// cache key and its first Turn reads the parent's cached prefix.
	child.Set(metaCacheKey, sessionCacheKey(parent))
	// The store's Create is the existence check, so two concurrent forks with
	// the same explicit NewID cannot both succeed.
	if err := r.createIdle(ctx, child); err != nil {
		return record.Info{}, err
	}
	return child.Info(), nil
}

// forkOf is the Record of the new Session, not stored yet: a clone of entries,
// the whole log of parent, or a fork that reads them where they are.
func forkOf(parent *record.Record, entries []record.Entry, request ForkRequest) (*record.Record, error) {
	parent, entries, err := forkSlice(parent, entries, request)
	if err != nil {
		return nil, err
	}
	if !request.Clone {
		return forkByRef(parent, request.NewID), nil
	}
	id := request.NewID
	if id == "" {
		id = text.NewID()
	}
	if request.At != 0 {
		return cloneRecordAt(entries, id, request.DropNotices)
	}
	return cloneRecord(entries, id, request.DropNotices)
}

// forkSlice returns the parent as it stood where request cuts it, with the
// Entries up to there.
func forkSlice(parent *record.Record, entries []record.Entry, request ForkRequest) (*record.Record, []record.Entry, error) {
	var err error
	switch {
	case request.Before != "":
		entries, err = entriesBefore(entries, request.Before)
	case request.At != 0:
		entries, err = entriesAt(entries, request.At)
	default:
		return parent, entries, nil
	}
	if err != nil {
		return nil, nil, err
	}
	parent, err = viewRecord(entries)
	return parent, entries, err
}

func forkByRef(parent *record.Record, newID string) *record.Record {
	var options []record.Option
	if newID != "" {
		options = append(options, record.WithID(newID))
	}
	return record.Fork(parent, options...)
}
