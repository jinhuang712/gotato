package record

import (
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// SchemaVersion is the version of the form of a Document.
const SchemaVersion = 1

// Document is the serializable form of a Record. Snapshot and FromDocument
// convert to and from a Record.
type Document struct {
	// SchemaVersion is the version the Document has the form of. 0, as in one
	// made by hand, is the current one.
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id"`
	ParentID      string `json:"parent_id,omitempty"`
	// RecordEpoch is the Record's identity as a log (Record.RecordEpoch).
	RecordEpoch string    `json:"record_epoch,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	// ParentSeq is the position of the parent's log the Record was forked at.
	ParentSeq uint64           `json:"parent_seq,omitempty"`
	Messages  []models.Message `json:"messages"`
	// EarlierRuns counts the Runs that ended before the Checkpoint the Record
	// was loaded from, whose Run records are not in Runs.
	EarlierRuns int               `json:"earlier_runs,omitempty"`
	Runs        []RunInfo         `json:"runs,omitempty"`
	Events      []core.Event      `json:"events,omitempty"`
	Usage       models.Usage      `json:"usage"`
	Compactions []core.Compaction `json:"compactions,omitempty"`
	Metadata    map[string]string `json:"metadata,omitempty"`
	// Segments are the Segments the Messages start with (Record.Segments);
	// their rendered Messages are the first of Messages.
	Segments []core.Segment `json:"segments,omitempty"`
	// Seq is the position of the last Entry the store held when this
	// Document was read; 0 for a Record never stored.
	Seq uint64 `json:"seq,omitempty"`
}

// UnmarshalJSON reads the Events of a document by their kind. One of a kind this
// version does not know, such as one a later version adds, is a
// core.UnknownEvent.
func (d *Document) UnmarshalJSON(data []byte) error {
	type plain Document
	aux := struct {
		*plain

		Events []json.RawMessage `json:"events,omitempty"`
	}{plain: (*plain)(d)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	d.Events = nil
	for _, raw := range aux.Events {
		event, err := core.UnmarshalEvent(raw)
		if err != nil {
			return err
		}
		d.Events = append(d.Events, event)
	}
	return nil
}

// Snapshot returns a deep-copied Document of the current state.
func (s *Record) Snapshot() Document {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return Document{
		SchemaVersion: SchemaVersion,
		ID:            s.id,
		ParentID:      s.parentID,
		RecordEpoch:   s.epoch,
		CreatedAt:     s.createdAt,
		UpdatedAt:     s.updatedAt,
		ParentSeq:     s.parentSeq,
		Messages:      cloneMessages(s.messages),
		EarlierRuns:   s.totals.baseRuns,
		Runs:          slices.Clone(s.totals.runs),
		Events:        slices.Clone(s.window.retained()),
		Usage:         s.totals.usage,
		Compactions:   slices.Clone(s.compactions),
		Metadata:      maps.Clone(s.metadata),
		Segments:      s.segments.list(),
		Seq:           s.log.head,
	}
}

// FromDocument rebuilds a Record from a persisted Document. A Document is a
// state, not an identity: the Record has an epoch of its own, new, whatever
// Document.RecordEpoch says, so a writer of a deleted Record can never write
// into the Record made from its Document. What its Segments closed, and the
// body of a spilled result, are in the log of the Record the Document was taken
// of, so each names that one. Its Events go on from the number of the last one
// the Document holds.
func FromDocument(doc Document) (*Record, error) {
	if doc.SchemaVersion != 0 && doc.SchemaVersion != SchemaVersion {
		return nil, models.ErrorOf(models.CodeNotSupported, "unsupported schema_version")
	}
	if doc.ID == "" {
		return nil, models.ErrorOf(models.CodeInvalidArgument, "document has no id")
	}
	s := blank()
	s.id, s.epoch = doc.ID, newEpoch()
	s.parentID, s.parentSeq = doc.ParentID, doc.ParentSeq
	s.createdAt, s.updatedAt = doc.CreatedAt, doc.UpdatedAt
	if s.createdAt.IsZero() {
		s.createdAt = s.now().UTC()
	}
	for _, segment := range doc.Segments {
		segment = segment.Clone()
		nameSources(&segment, doc.ID, doc.RecordEpoch)
		s.segments.add(segment)
		s.segments.used = append(s.segments.used, segment.Number)
	}
	if s.segments.prefixLen() > len(doc.Messages) {
		// [DATA-LOSS] with fewer Messages than its Segments render, where the tail starts would be a guess.
		return nil, models.ErrorOf(models.CodeInvalidArgument, "document holds fewer messages than its segments render")
	}
	s.messages = spillsOf(cloneMessages(doc.Messages), doc.ID, doc.RecordEpoch)
	s.startTail()
	s.compactions = slices.Clone(doc.Compactions)
	s.setMetadata(maps.Clone(doc.Metadata))
	s.totals = runTotals{runs: slices.Clone(doc.Runs), baseRuns: doc.EarlierRuns, usage: doc.Usage}
	for _, run := range s.totals.runs {
		s.noteEnd(run)
	}
	for _, event := range doc.Events {
		s.window.retain(event)
		s.log.last = max(s.log.last, event.Head().Number)
	}
	return s, nil
}
