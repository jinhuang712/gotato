package compaction

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// noOriginalError is an ErrNoOriginal that adds what a model can read instead, in
// text for the model, such as the refs of the results the Record holds.
type noOriginalError struct{ hint string }

func (noOriginalError) Error() string        { return ErrNoOriginal.Error() }
func (noOriginalError) Is(target error) bool { return target == ErrNoOriginal }
func (e noOriginalError) Hint() string       { return e.hint }

// OriginalsOf is the Originals of a record.Record: a Message or a Tool Result is
// read from the Context, and then from the Entries each Segment closed over,
// newest Segment first. The body of a spilled result is read where its Message
// says it is, from the live Record's cache or else from log. log is the Store of
// the Record. It also lists the Record's Segments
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
		return o.find(ctx, func(m models.Message) bool { return m.ID == id && m.Role != models.RoleToolResult })
	case ref.KindResult:
		return o.resultWithCall(ctx, models.ToolCallID(r.ID))
	}
	return models.Message{}, noOriginalError{hint: o.listRefs()}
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
	// The result is what was asked for: when its call cannot be read, it goes
	// back without it.
	if message, err := o.find(ctx, asks); err == nil {
		result.ToolCalls = []models.ToolCall{message.ToolCalls[slices.IndexFunc(message.ToolCalls, asked)]}
	}
	return result, nil
}

// result is the Tool Result of call, with its full text when it was spilled.
func (o recordOriginals) result(ctx context.Context, call models.ToolCallID) (models.Message, error) {
	found, err := o.find(ctx, func(m models.Message) bool { return m.ToolResult != nil && m.ToolResult.CallID == call })
	if err != nil {
		return models.Message{}, err
	}
	return o.whole(ctx, found)
}

// whole implements spillReader.
func (o recordOriginals) whole(ctx context.Context, message models.Message) (models.Message, error) {
	if !isSpilled(message) {
		return message, nil
	}
	body, pruned, err := SpilledBody(ctx, o.rec, o.log, *message.ToolResult.Spilled)
	if pruned || errors.Is(err, record.ErrNotFound) {
		return models.Message{}, ErrRemoved
	}
	if err != nil {
		return models.Message{}, err
	}
	// The preview stands in place of the text; a Part of another kind was kept.
	message = message.Clone()
	message.Parts = slices.DeleteFunc(message.Parts, func(part models.ContentPart) bool { return part.Kind == models.ContentKindText })
	message.Parts = slices.Insert(message.Parts, 0, models.ContentPart{Kind: models.ContentKindText, Text: body})
	message.ToolResult.Spilled = nil
	return message, nil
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
	for _, at := range slices.Backward(closedOver(o.rec.Segments())) {
		messages, complete, err := o.committed(ctx, at)
		if err != nil {
			return models.Message{}, err
		}
		gap = gap || !complete
		if message, ok := lastMatch(messages, match); ok {
			return message, nil
		}
	}
	if gap {
		return models.Message{}, ErrRemoved
	}
	return models.Message{}, noOriginalError{hint: o.listRefs()}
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

// committed reads the Messages of one Segment's range from the log. complete is
// false when some are gone.
func (o recordOriginals) committed(ctx context.Context, at core.MergedSegment) (messages []models.Message, complete bool, err error) {
	source := at.Source
	source.SessionID = cmp.Or(source.SessionID, models.SessionID(o.rec.ID()))
	same, err := sameRecord(ctx, o.log, string(source.SessionID), source.RecordEpoch)
	// [DATA-LOSS] a Record deleted and created again under the same ID must not be read as the history a fork inherited.
	if err != nil || !same {
		return nil, false, err
	}
	messages, complete, err = committedMessages(ctx, o.log, source)
	if closing, ok := o.closing(at.Number); ok && err == nil {
		messages = between(messages, closing.FromMessageID, closing.ToMessageID)
		// [DATA-LOSS] a closed Message that no Entry of the range holds must not pass for one that never was.
		complete = complete && len(messages) >= closing.ReplacedMessages
	}
	return messages, complete, err
}

// closing is the compaction that closed the Segment n, when the Record lists it.
func (o recordOriginals) closing(n int) (core.Compaction, bool) {
	for _, compaction := range slices.Backward(o.rec.Compactions()) {
		if compaction.Segment == n && len(compaction.Merged) == 0 {
			return compaction, true
		}
	}
	return core.Compaction{}, false
}

// between returns the messages from the one with the ID from to the one with
// the ID to: the first Entry of a Record can hold more Messages than one
// Segment closed. With one end gone it goes as far as there are messages.
func between(messages []models.Message, from, to models.MessageID) []models.Message {
	at := func(id models.MessageID) int {
		return slices.IndexFunc(messages, func(message models.Message) bool { return id != "" && message.ID == id })
	}
	first, last := at(from), at(to)
	if first < 0 && last < 0 {
		// [DATA-LOSS] a range with neither end is of another log, and its Messages must not be read as the Segment's.
		return nil
	}
	if last >= 0 {
		messages = messages[:last+1]
	}
	return messages[max(first, 0):]
}

// Segment implements Originals.
func (o recordOriginals) Segment(ctx context.Context, n int) ([]models.Message, bool, error) {
	for _, at := range closedOver(o.rec.Segments()) {
		if at.Number == n {
			return o.committed(ctx, at)
		}
	}
	return nil, false, noOriginalError{}
}

// listRefs says which results the Context holds, for an error that names a
// ref that is not one.
func (o recordOriginals) listRefs() string {
	calls, _ := o.rec.SpilledResults()
	if len(calls) == 0 {
		return "this conversation has no spilled result"
	}
	refs := make([]string, len(calls))
	for i, call := range calls {
		refs[i] = ref.Result(string(call)).String()
	}
	return "the results you can read are " + strings.Join(refs, ", ")
}
