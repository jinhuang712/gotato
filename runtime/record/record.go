package record

import (
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// Record is what the Store keeps of a Session: what happened in it. It is safe
// for concurrent use; the live core.Session that runs against it must still
// be the only writer of Messages during a Run.
type Record struct {
	state

	// mu guards every field but spilled, which has a lock of its own.
	// The exported methods take it, and so do the functions that record hands to
	// the packages above it; every unexported method expects it to be held.
	// [CONCURRENCY] it is one lock for all the groups: a write changes several of them in one step, and a reader between two of them would see half of it.
	mu sync.RWMutex

	// What the Record is. The ID, the parent and the time it was created are set
	// before the Record is shared and never change after that.
	id       string
	parentID string
	// parentSeq is the parent's head when this Record was forked from it.
	parentSeq uint64
	// epoch is the Record's identity as a log (see RecordEpoch).
	epoch     string
	createdAt time.Time
	updatedAt time.Time
	now       func() time.Time

	log logState
	// journal is nil for a Record that is not written: one that was never
	// stored, or that is only read.
	journal *journal
	// left is what the last writer left open, until the next one settles it.
	left   unsettled
	window eventWindow
	// importedRun is the open Run a Document brought (FromDocument), until the
	// Record's own log starts. It went in another log.
	importedRun models.RunID

	// spilled caches the bodies of spilled results this live Record wrote or
	// read, by the Entry's position; see spilled.go.
	spilled spillCache
}

// Option configures New.
type Option func(*Record)

// WithID sets the Session ID. Default: a random 16-byte hex ID.
func WithID(id string) Option { return func(s *Record) { s.id = id } }

// WithMetadata sets initial application metadata.
func WithMetadata(metadata map[string]string) Option {
	return func(s *Record) { s.metadata = maps.Clone(metadata) }
}

// WithMessages sets the Messages a new Record starts with, as history that
// its first Entry holds rather than Messages committed one by one. One that has
// no ID gets one in the Record.
func WithMessages(messages ...models.Message) Option {
	return func(s *Record) { s.messages = cloneMessages(messages) }
}

// New creates an empty Record.
func New(options ...Option) *Record {
	s := blank()
	for _, option := range options {
		if option != nil {
			option(s)
		}
	}
	if s.id == "" {
		s.id = text.NewID()
	}
	s.setMetadata(s.metadata)
	s.startTail()
	s.epoch = newEpoch()
	s.createdAt = s.now().UTC()
	s.updatedAt = s.createdAt
	return s
}

// blank is a Record of nothing yet, without an identity.
func blank() *Record {
	s := &Record{now: time.Now, window: eventWindow{limit: eventLimit}}
	s.segments = newSegmentBook()
	s.setMetadata(nil)
	return s
}

// ID returns the Session identity.
func (s *Record) ID() string { return s.id }

// ParentID returns the Session this one was forked from, or "".
func (s *Record) ParentID() string { return s.parentID }

// CreatedAt returns the creation time.
func (s *Record) CreatedAt() time.Time { return s.createdAt }

// UpdatedAt returns the time of the last mutation.
func (s *Record) UpdatedAt() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.updatedAt
}

// Messages implements core.Transcript. The returned slice is a copy.
func (s *Record) Messages() []models.Message {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneMessages(s.messages)
}

// Len returns the number of committed Messages without copying them.
func (s *Record) Len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.messages)
}

// Append implements core.Transcript. The Message is stored by the Event
// that carries it, which the live Session writes next.
func (s *Record) Append(message models.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = append(s.messages, message.Clone())
	s.touch()
	return nil
}

// Capabilities implements core.Transcript: a Record is a Journal that keeps
// and reads back its Events, and spills. It is durable only while it is written.
func (s *Record) Capabilities() core.Capabilities {
	s.mu.RLock()
	durable := s.journal != nil
	s.mu.RUnlock()
	return core.Capabilities{ID: s.id, Journal: s, Durable: durable, Spill: true, Events: s}
}

// header is the Header of an Event the Record itself produces.
func (s *Record) header() core.Header {
	return core.NewHeader(models.SessionID(s.id), "", 0)
}

// PendingNotices returns the notices that were queued and neither committed
// nor dropped, in the order they were queued. The next Run on any instance
// queues them again.
func (s *Record) PendingNotices() []core.PendingNotice {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneNotices(s.notices)
}

// Compactions returns the compaction history.
func (s *Record) Compactions() []core.Compaction {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.compactions)
}

// Metadata returns a copy of the application metadata.
func (s *Record) Metadata() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return maps.Clone(s.metadata)
}

// Get returns one metadata value.
func (s *Record) Get(key string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	value, ok := s.metadata[key]
	return value, ok
}

// Set writes one metadata value. An empty value deletes the key. Setting the
// value a key already has changes nothing, so it adds nothing to the log.
func (s *Record) Set(key, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.holds(key, value) {
		return
	}
	s.set(key, value)
	s.queue(core.MetadataChanged{Header: s.header(), Key: key, Value: value})
}

func (s *Record) touch() { s.updatedAt = s.now().UTC() }

// Record implements these Extensions, which the compiler checks here.
var _ core.EventSource = (*Record)(nil)
var _ core.Journal = (*Record)(nil)
var _ core.Transcript = (*Record)(nil)
