package record

import (
	"maps"
	"slices"
	"strings"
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
	// mu guards every field below it but spilled, which has a lock of its own.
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

	// What the Session holds now.
	messages    []models.Message
	compactions []core.Compaction
	metadata    map[string]string
	// notices are the notices queued and neither committed nor dropped; a
	// Checkpoint keeps them, so a Record loaded from it knows them too.
	notices []core.PendingNotice

	segments segmentBook
	totals   runTotals
	window   eventWindow
	log      logState
	replay   replayState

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
// its first Entry holds rather than Messages committed one by one.
func WithMessages(messages ...models.Message) Option {
	return func(s *Record) { s.messages = cloneMessages(messages) }
}

// New creates an empty Record.
func New(options ...Option) *Record {
	s := &Record{now: time.Now, segments: newSegmentBook(), window: eventWindow{limit: defaultEventLimit}, replay: replayState{retainRead: true}}
	for _, option := range options {
		if option != nil {
			option(s)
		}
	}
	if s.id == "" {
		s.id = text.NewID()
	}
	if s.metadata == nil {
		s.metadata = map[string]string{}
	}
	s.epoch = newEpoch()
	s.createdAt = s.now().UTC()
	s.updatedAt = s.createdAt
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
// and reads back its Events, and spills. It is durable only once it is stored, which is when its log is on.
func (s *Record) Capabilities() core.Capabilities {
	s.mu.RLock()
	durable := s.log.on
	s.mu.RUnlock()
	return core.Capabilities{ID: s.id, Journal: s, Durable: durable, Spill: true, Events: s}
}

// header is the Header of an Event the Record itself produces.
func (s *Record) header() core.Header {
	return core.NewHeader(models.SessionID(s.id), "", 0)
}

// PendingNotices returns the notices that were queued and neither committed
// nor dropped, in the order they were queued. The next Run on any instance
// queues them again (F4.4).
func (s *Record) PendingNotices() []core.PendingNotice {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.notices)
}

// dropQueued ends the messages that a Writer that stopped left queued: each
// gets a message_dropped, so the Record never keeps a message that was accepted
// and is resolved by nothing. The caller holds the lock.
func (s *Record) dropQueued(why core.DropWhy) {
	for _, queued := range s.replay.queued {
		header := s.header()
		header.RunID = queued.RunID
		s.emit(core.MessageDropped{Header: header, MessageID: queued.MessageID, Source: queued.Source, Why: why})
	}
	s.replay.queued = nil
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
	if s.metadataUnchangedLocked(key, value) {
		return
	}
	s.applyMetadataLocked(key, value)
	s.touch()
	s.emit(core.MetadataChanged{Header: s.header(), Key: key, Value: value})
}

// metadataUnchangedLocked reports whether setting or deleting key changes nothing.
func (s *Record) metadataUnchangedLocked(key, value string) bool {
	current, ok := s.metadata[key]
	return current == value && (ok || value == "")
}

// applyMetadataLocked sets key, or deletes it when value is empty.
func (s *Record) applyMetadataLocked(key, value string) {
	if value == "" {
		delete(s.metadata, key)
	} else {
		s.metadata[key] = value
	}
}

func (s *Record) touch() { s.updatedAt = s.now().UTC() }

// Results that Fork writes for the Tool calls of a Run that was going on in
// the parent when it was forked. The Record's own repair says the instance
// stopped, which is true only of a writer that is gone; the parent's writer
// may be alive and about to answer these calls.
const (
	forkedToolResult       = "This tool had not finished when the Session was forked. Whether it took effect is unknown."
	forkedNotRunToolResult = "This tool call had not started when the Session was forked."
)

// forkedRepairs returns messages with the results that repair added (their
// IDs start with "repair-") worded for a fork. The messages are copied.
func forkedRepairs(messages []models.Message) []models.Message {
	out := slices.Clone(messages)
	for i, message := range out {
		if message.Role != models.RoleToolResult || message.ToolResult == nil || !strings.HasPrefix(string(message.ID), "repair-") {
			continue
		}
		text := forkedNotRunToolResult
		if message.ToolResult.Executed {
			text = forkedToolResult
		}
		out[i] = repairResultWith(models.ToolCall{ID: message.ToolResult.CallID}, message.ToolResult.Executed, text)
	}
	return out
}

// forkedSpills returns messages with every spilled result that does not name a
// Record yet naming parentID: the body is an Entry of the parent's log, and
// the fork's own log does not hold it. The messages are copied when one
// changes.
func forkedSpills(messages []models.Message, parentID, parentEpoch string) []models.Message {
	var out []models.Message
	for i, message := range messages {
		result := message.ToolResult
		if result == nil || result.Spilled == nil || result.Spilled.SessionID != "" {
			continue
		}
		if out == nil {
			out = slices.Clone(messages)
		}
		spilled := *result.Spilled
		spilled.SessionID = models.SessionID(parentID)
		spilled.RecordEpoch = parentEpoch
		copied := *result
		copied.Spilled = &spilled
		out[i].ToolResult = &copied
	}
	if out == nil {
		return messages
	}
	return out
}

// Fork creates the Record of a new Session from the current state of parent.
// The fork has its own ID, records the parent ID and the point of the
// parent's log it branches at, copies Messages, Segments, Usage, Compactions
// and Metadata (unless options set the Metadata), and starts with
// empty Run and Event records. It is a state
// operation: no relationship between Sessions is implied.
//
// A parent with a Run in flight is copied as its Record shows it. The Tool
// calls of that Run that have no result yet are answered in the fork as not
// finished at the time of the fork, not as the repair of a Record whose writer
// stopped, since the parent's writer may be alive and about to answer them.
func Fork(parent *Record, options ...Option) *Record {
	doc := parent.Snapshot()
	parentSeq := parent.Head()
	child := New(options...)
	child.mu.Lock()
	defer child.mu.Unlock()
	child.parentID = doc.ID
	child.parentSeq = parentSeq
	child.messages = forkedSpills(doc.Messages, doc.ID, doc.RecordEpoch)
	parent.mu.RLock()
	midRun := parent.totals.running != ""
	parent.mu.RUnlock()
	if midRun {
		child.messages = forkedRepairs(child.messages)
	}
	child.totals.usage = doc.Usage
	child.compactions = doc.Compactions
	child.inheritSegments(doc.ID, doc.RecordEpoch, doc.Segments, parent.maxSegmentNumber(), parent.positionTimes())
	if len(child.metadata) == 0 {
		child.metadata = doc.Metadata
		if child.metadata == nil {
			child.metadata = map[string]string{}
		}
	}
	child.updatedAt = child.now().UTC()
	return child
}

// Record implements these Extensions, which the compiler checks here.
var _ core.EventSource = (*Record)(nil)
var _ core.Journal = (*Record)(nil)
var _ core.Transcript = (*Record)(nil)
