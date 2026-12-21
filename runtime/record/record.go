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

// replyPart is the text and reasoning a streaming reply produced, collected
// while a log is read.
type replyPart struct {
	RunID     models.RunID
	MessageID models.MessageID
	Text      string
	Reasoning string
}

// Record is what the Store keeps of a Session: what happened in it. It is safe
// for concurrent use; the live core.Session that runs against it must still
// be the only writer of Messages during a Run.
type Record struct {
	mu       sync.RWMutex
	id       string
	parentID string
	// epoch is the Record's identity as a log (see RecordEpoch).
	epoch     string
	createdAt time.Time
	updatedAt time.Time
	messages  []models.Message
	runs      []RunInfo
	// events is the window of stored Events the Record keeps in memory, in a
	// ring once it is full: eventHead is the position of the oldest Event.
	events      []core.Event
	eventHead   int
	usage       models.Usage
	compactions []core.Compaction
	metadata    map[string]string
	// loaded are the Tools the model loaded, in the order it did.
	loaded     []string
	eventLimit int
	now        func() time.Time

	// closed holds every Segment the Record has seen closed, by number, and
	// used the numbers of those the Context starts with, in order: the
	// first Messages of messages are their rendered Messages. maxSegment is
	// the highest number seen.
	closed     map[int]core.Segment
	used       []int
	maxSegment int
	// positions says where each Message since the last Checkpoint was
	// committed.
	positions map[models.MessageID]core.MessagePosition

	// parentSeq is the parent's head when this Record was forked from it.
	parentSeq uint64
	// copied are the Entries of another Record that a clone's log starts with,
	// until its first write takes them.
	copied []Entry
	// head is the Seq of the last Entry the store holds, and last the number
	// of the last Event numbered, stored or not. logging turns on once the
	// Record is stored; from then on every change queues its Event in
	// pending, until a write takes it.
	head    uint64
	last    uint64
	logging bool
	pending []core.Event
	// instance names the Instance whose writes this Record's Entries are,
	// and claim the Record's writer as its facts last named it.
	instance string
	claim    Claim
	// running is the Run that started and has not ended. baseRuns counts
	// the Runs of a Record loaded from its last Checkpoint whose Run records
	// are before it and were not read.
	running models.RunID
	busy    bool
	// notices are the notices queued and neither committed nor dropped; a
	// Checkpoint keeps them, so a Record loaded from it knows them too.
	notices []core.PendingNotice
	// queued are the user messages queued (message_queued) and neither
	// committed nor dropped in the facts read since the last Checkpoint, for
	// the Writer that takes the Record over to drop (takeOver).
	queued []core.MessageQueued
	// lastRunEnd is when the last Run that ended did; a Checkpoint keeps it,
	// so a Record loaded from it knows it too.
	lastRunEnd time.Time
	// ended is the Run that ended at lastRunEnd, and endedReply the start of
	// the last text of it, for the listing view. No Checkpoint keeps them, so
	// a Record loaded from one takes them from its Header.
	ended      RunInfo
	endedReply string
	baseRuns   int
	// started and openParts hold, while a log is read, the Tool calls that
	// started (scoped to their assistant message index) and the replies that
	// were streaming, for repair.
	started     map[startedCall]bool
	lastToolIdx int
	openParts   []replyPart
	// retainRead says Events read from a log are kept in the window.
	retainRead bool
	// spilled caches the bodies of spilled results this live Record wrote or
	// read, by the Entry's position; see spilled.go.
	spilled spillCache
	// cutOff holds the Cut-off replies that reading a log made out of the
	// parts of replies whose Messages never arrived.
	cutOff []models.Message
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
	s := &Record{eventLimit: defaultEventLimit, now: time.Now, retainRead: true, closed: map[int]core.Segment{}, positions: map[models.MessageID]core.MessagePosition{}}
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
// and reads back its Events and the loaded Tools, and spills. It is durable
// only once it is stored, which is when its log is on.
func (s *Record) Capabilities() core.Capabilities {
	s.mu.RLock()
	durable := s.logging
	s.mu.RUnlock()
	return core.Capabilities{ID: s.id, Journal: s, Durable: durable, Spill: true, Events: s, Loaded: s}
}

// header is the Header of an Event the Record itself produces.
func (s *Record) header() core.Header {
	return core.NewHeader(models.SessionID(s.id), "", 0)
}

// load adds a Tool to the loaded ones. The caller holds the lock.
func (s *Record) load(id string) {
	if !slices.Contains(s.loaded, id) {
		s.loaded = append(s.loaded, id)
	}
}

// unload removes a Tool from the loaded ones. The caller holds the lock.
func (s *Record) unload(id string) {
	s.loaded = slices.DeleteFunc(s.loaded, func(have string) bool { return have == id })
}

// LoadedTools returns the qualified IDs of the catalog Tools the model loaded
// in the Session, in the order it did. A Session offers them again in later
// Runs on any instance, a fork inherits them, and a Checkpoint keeps them.
func (s *Record) LoadedTools() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.loaded)
}

// SetLoadedTools replaces the Tools the Record holds as loaded with ids, in
// that order, and records no Event: a compaction narrows them just before the
// Checkpoint that keeps them, and emits a ToolUnloaded for each it drops. It
// runs only on the Session goroutine, between Turns.
func (s *Record) SetLoadedTools(ids []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loaded = slices.Clone(ids)
}

// PendingNotices returns the notices that were queued and neither committed
// nor dropped, in the order they were queued. The next Run on any instance
// queues them again (F4.4).
func (s *Record) PendingNotices() []core.PendingNotice {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.notices)
}

// foldQueued applies what a message Event says about the messages queued and
// not yet resolved. The caller holds the lock.
func (s *Record) foldQueued(event core.Event) {
	switch e := event.(type) {
	case core.MessageQueued:
		s.queued = append(s.queued, e)
	case core.MessageCommitted:
		s.queued = slices.DeleteFunc(s.queued, func(q core.MessageQueued) bool { return q.MessageID == e.Message.ID })
	case core.MessageDropped:
		s.queued = slices.DeleteFunc(s.queued, func(q core.MessageQueued) bool { return q.MessageID == e.MessageID })
	}
}

// dropQueued ends the messages that a Writer that stopped left queued: each
// gets a message_dropped, so the Record never keeps a message that was accepted
// and is resolved by nothing. The caller holds the lock.
func (s *Record) dropQueued(why string) {
	for _, queued := range s.queued {
		header := s.header()
		header.RunID = queued.RunID
		s.emit(core.MessageDropped{Header: header, MessageID: queued.MessageID, Source: queued.Source, Why: why})
	}
	s.queued = nil
}

// foldNotice applies what a notice Event says about the pending notices. The
// caller holds the lock.
func (s *Record) foldNotice(event core.Event) {
	switch e := event.(type) {
	case core.NoticeQueued:
		// Only a service's notice is durable. Gotato's own, such as time_away,
		// is worked out afresh at each Run start, so keeping one would only
		// risk a stale or a duplicate.
		if e.Source != models.NoticeSourceService {
			return
		}
		s.notices = append(s.notices, core.PendingNotice{MessageID: e.MessageID, Kind: e.NoticeKind, Source: e.Source, Text: e.Text, Number: e.Number})
	case core.NoticeCommitted:
		s.notices = slices.DeleteFunc(s.notices, func(p core.PendingNotice) bool { return p.Number == e.Queued && e.Queued != 0 })
	case core.MessageDropped:
		if e.Source == core.MessageSourceNotice {
			s.notices = slices.DeleteFunc(s.notices, func(p core.PendingNotice) bool { return p.MessageID == e.MessageID })
		}
	}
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
// parent's log it branches at, copies Messages, Segments, Usage, Compactions,
// loaded Tools and Metadata (unless options set the Metadata), and starts with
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
	midRun := parent.running != ""
	parent.mu.RUnlock()
	if midRun {
		child.messages = forkedRepairs(child.messages)
	}
	child.usage = doc.Usage
	child.compactions = doc.Compactions
	child.loaded = doc.LoadedTools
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
var _ core.LoadedToolSource = (*Record)(nil)
var _ core.Transcript = (*Record)(nil)
