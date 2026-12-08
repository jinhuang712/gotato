package host

import (
	"context"
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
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
	// Rewind refuses is refused here too.
	Before models.MessageID
	// Clone copies the history into the new Session, so the two share nothing:
	// either can be deleted, and the new one goes back to a Message of the
	// history as the old one does. Without it the new Session starts with the
	// Context alone, writes one Entry for it, and reads the originals of its
	// Segments and its large results from the Session it was forked from,
	// which must outlive it: that is for short work beside a Session, such as
	// another Agent's. A clone of a Session with a Run in flight is refused
	// with busy, unless Before names where it starts.
	Clone bool
	// DropNotices are the kinds of waiting notice a clone starts without, as
	// RewindRequest's are. A fork that is no clone starts with none.
	DropNotices []string
	// Metadata is set in the new Session over what it inherits; an empty value
	// deletes its key. A key under ReservedPrefix fails the request with
	// ErrReservedKey, before anything is written.
	Metadata map[string]string
}

// Fork creates a new Session from another one, and returns its listing
// columns. It writes the store and activates nothing, so a draining Runner
// forks too. From then on they are two Sessions; Rewind takes one back instead.
func (r *Runner) Fork(ctx context.Context, request ForkRequest) (record.Info, error) {
	if err := refuseReserved(request.Metadata); err != nil {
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
	for _, key := range slices.Sorted(maps.Keys(request.Metadata)) {
		child.Set(key, request.Metadata[key])
	}
	// The child starts with its parent's history, so it keeps its parent's
	// cache key and its first Turn reads the parent's cached prefix.
	child.Set(metaCacheKey, sessionCacheKey(parent))
	// The store's Create is the existence check, so two concurrent forks with
	// the same explicit NewID cannot both succeed.
	childAgent, _ := child.Get(metaAgent)
	if _, err := r.create(ctx, child, childAgent, store.WithIdle()); err != nil {
		return record.Info{}, err
	}
	return child.Info(), nil
}

// forkOf is the Record of the new Session, not stored yet: a clone of entries,
// the whole log of parent, or a fork that reads them where they are.
func forkOf(parent *record.Record, entries []record.Entry, request ForkRequest) (*record.Record, error) {
	if request.Before != "" {
		var err error
		if entries, err = entriesBefore(entries, request.Before); err != nil {
			return nil, err
		}
		if parent, err = viewRecord(entries); err != nil {
			return nil, err
		}
	}
	if !request.Clone {
		var options []record.Option
		if request.NewID != "" {
			options = append(options, record.WithID(request.NewID))
		}
		return record.Fork(parent, options...), nil
	}
	id := request.NewID
	if id == "" {
		id = record.New().ID()
	}
	return cloneRecord(entries, id, request.DropNotices)
}
