package compaction

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// noOriginal is an ErrNoOriginal that adds what a model can read instead, in
// text for the model, such as the refs of the results the Record holds.
type noOriginal struct{ hint string }

func (e noOriginal) Error() string        { return ErrNoOriginal.Error() }
func (e noOriginal) Is(target error) bool { return target == ErrNoOriginal }
func (e noOriginal) Hint() string         { return e.hint }

// OriginalsOf is the Originals of a record.Record: a Tool Result that was
// spilled is read from the live Record's cache or else from log, by the
// position its Message records, and any other Message or Tool Result from the
// Context, and then from the Entries each Segment closed over, newest Segment
// first. log is the Store of the Record. It also lists the Record's Segments
// (Segments), so ReadBack offers read_segment only once it has one.
func OriginalsOf(rec *record.Record, log EntryLog) Originals {
	return recordOriginals{rec: rec, log: log}
}

type recordOriginals struct {
	rec *record.Record
	log EntryLog
}

// Segments lists the Segments of the Record's Context.
func (o recordOriginals) Segments() []core.Segment { return o.rec.Segments() }

// Ref implements Originals.
func (o recordOriginals) Ref(ctx context.Context, r ref.Ref) (models.Message, error) {
	switch r.Kind {
	case ref.KindMessage:
		id := models.MessageID(r.ID)
		return o.find(ctx, func(m models.Message) bool {
			return m.ID == id && m.ToolResult == nil && (m.Role == models.RoleUser || m.Role == models.RoleAssistant)
		})
	case ref.KindResult:
		return o.resultWithCall(ctx, models.ToolCallID(r.ID))
	}
	return models.Message{}, noOriginal{hint: o.listRefs()}
}

// resultWithCall is the result of call, with the call itself in its ToolCalls
// when a Segment closed over it: the Context then shows neither.
func (o recordOriginals) resultWithCall(ctx context.Context, id models.ToolCallID) (models.Message, error) {
	result, err := o.result(ctx, id)
	if err != nil {
		return result, err
	}
	asked := func(call models.ToolCall) bool { return call.ID == id }
	asks := func(m models.Message) bool { return slices.ContainsFunc(m.ToolCalls, asked) }
	if _, shown := lastMatch(o.rec.Messages(), asks); shown {
		return result, nil
	}
	if message, err := o.find(ctx, asks); err == nil {
		result.ToolCalls = []models.ToolCall{message.ToolCalls[slices.IndexFunc(message.ToolCalls, asked)]}
	}
	return result, nil
}

func (o recordOriginals) result(ctx context.Context, call models.ToolCallID) (models.Message, error) {
	_, byCall := o.rec.SpilledResults()
	spilled, found := byCall[call]
	if !found && len(o.rec.Segments()) > 0 {
		// The Context no longer holds the Message of a call that a Segment
		// closed over; its Entry is still in the log.
		var err error
		spilled, found, err = findSpilledOf(ctx, o.rec, o.log, call)
		if err != nil && !errors.Is(err, record.ErrNotFound) {
			return models.Message{}, err
		}
	}
	if !found {
		// A result under one page is not spilled: it is read from the Record
		// like a message.
		return o.find(ctx, func(m models.Message) bool { return m.ToolResult != nil && m.ToolResult.CallID == call })
	}
	body, pruned, err := SpilledBody(ctx, o.rec, o.log, spilled)
	if errors.Is(err, record.ErrNotFound) {
		pruned, err = true, nil
	}
	if err != nil {
		return models.Message{}, err
	}
	if pruned {
		return models.Message{}, ErrRemoved
	}
	return models.Message{
		Role:       models.RoleToolResult,
		Parts:      []models.ContentPart{{Kind: models.ContentKindText, Text: body}},
		ToolResult: &models.ToolResult{CallID: call, Status: models.ToolResultStatusOK},
	}, nil
}

// find looks for the latest Message that match accepts: in the Context, which
// holds the tail, and then in the Entries of each Segment
// (committedMessages), newest first. A Message that is in none of
// them is ErrRemoved when some of those Entries are gone or were not recorded,
// so it may have been in them, and ErrNoOriginal otherwise.
func (o recordOriginals) find(ctx context.Context, match func(models.Message) bool) (models.Message, error) {
	if message, ok := lastMatch(o.rec.Messages(), match); ok {
		return message, nil
	}
	gap := false
	refs, _ := refsOf(o.rec.Segments())
	for _, at := range slices.Backward(refs) {
		messages, complete, same, err := o.committed(ctx, at)
		if err != nil {
			return models.Message{}, err
		}
		gap = gap || !same || !complete
		if message, ok := lastMatch(messages, match); ok {
			return message, nil
		}
	}
	if gap {
		return models.Message{}, ErrRemoved
	}
	return models.Message{}, noOriginal{hint: o.listRefs()}
}

// lastMatch returns the latest of messages that match accepts.
func lastMatch(messages []models.Message, match func(models.Message) bool) (models.Message, bool) {
	for _, message := range slices.Backward(messages) {
		if match(message) {
			return message, true
		}
	}
	return models.Message{}, false
}

// committed reads the Messages of one Segment's range from the log. same is
// false when the Record was deleted and created again under the same ID, which
// is not the history a fork inherited.
// [DATA-LOSS] a Record deleted and created again under the same ID must not be read as the history a fork inherited.
func (o recordOriginals) committed(ctx context.Context, at segmentRef) (messages []models.Message, complete, same bool, err error) {
	id := o.rec.ID()
	if at.source.SessionID != "" {
		id = string(at.source.SessionID)
	}
	same, err = sameRecord(ctx, o.log, id, at.source.RecordEpoch)
	if err != nil || !same {
		return nil, false, same, err
	}
	messages, complete, err = committedMessages(ctx, o.log, id, at.source.FromNumber, at.source.ToNumber)
	return messages, complete, true, err
}

// Segment implements Originals.
func (o recordOriginals) Segment(ctx context.Context, n int) ([]models.Message, bool, error) {
	refs, _ := refsOf(o.rec.Segments())
	at := slices.IndexFunc(refs, func(r segmentRef) bool { return r.number == n })
	if at < 0 {
		return nil, false, noOriginal{}
	}
	messages, complete, _, err := o.committed(ctx, refs[at])
	return messages, complete, err
}

// listRefs says which results the Context holds, for an error that names a
// ref that is not one.
func (o recordOriginals) listRefs() string {
	calls, _ := o.rec.SpilledResults()
	if len(calls) == 0 {
		return "; this conversation has no spilled result"
	}
	refs := make([]string, len(calls))
	for i, call := range calls {
		refs[i] = ref.Result(string(call)).String()
	}
	return "; the results you can read are " + strings.Join(refs, ", ")
}
