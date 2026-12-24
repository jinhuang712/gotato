package wire

import (
	"cmp"
	"encoding/json"

	"github.com/jinhuang712/gotato/models"
)

// replyEvents is what a Decoder says of a reply, as ModelEvents in order. It
// holds what is the same for every wire API: our Tool IDs, what a reply used, and
// how it ends. The decoder that embeds it keeps only what its own protocol needs
// to be read.
type replyEvents struct {
	names    wireNames
	model    string
	usage    models.Usage
	queue    []models.ModelEvent
	finished bool
}

func (r *replyEvents) add(event models.ModelEvent) { r.queue = append(r.queue, event) }

// text adds a piece of the answer.
func (r *replyEvents) text(text string, phase models.TextPhase) {
	if text != "" {
		r.add(models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: text, Phase: phase})
	}
}

// phase names the phase of the text already sent.
func (r *replyEvents) phase(phase models.TextPhase) {
	r.add(models.ModelEvent{Kind: models.ModelEventKindTextDelta, Phase: phase})
}

// reasoning adds a piece of the thinking.
func (r *replyEvents) reasoning(text string, phase models.TextPhase) {
	if text != "" {
		r.add(models.ModelEvent{Kind: models.ModelEventKindReasoningDelta, Text: text, Phase: phase})
	}
}

// signed ends a block of thinking with the artifact a later request sends back.
func (r *replyEvents) signed(artifact []byte) {
	r.add(models.ModelEvent{Kind: models.ModelEventKindReasoningDone, ReasoningArtifact: artifact})
}

// opened says that the model began to write a call of the function name.
func (r *replyEvents) opened(id, name string) {
	r.add(models.ModelEvent{Kind: models.ModelEventKindToolCallOpened, ToolCall: &models.ToolCall{ID: models.ToolCallID(id), ToolID: r.names.toolID(name)}})
}

// call adds a call of the function name, with its arguments as they were written.
//
// [LIMITATION] a call is added once no more of its arguments comes, never in pieces, because the Session runs a call only on arguments that are whole JSON.
func (r *replyEvents) call(id, name, arguments string, signature []byte) {
	r.add(models.ModelEvent{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{
		ID: models.ToolCallID(id), ToolID: r.names.toolID(name), Arguments: []byte(arguments), Signature: signature,
	}})
}

// isTold reports whether a call that is not told when its reply ended for stop
// can be: it needs an ID and a name. One that the output limit cut off before
// it had both is left out, since nobody can answer it. In any other reply the
// model asked for a tool that cannot be named, and to end the Turn as a final
// answer would hide that.
func isTold(id, name string, stop models.StopReason) (bool, error) {
	named := id != "" && name != ""
	if !named && stop != models.StopReasonMaxTokens {
		return false, protocolFailure("the provider sent a function call with no name or no ID")
	}
	return named, nil
}

// used says what the reply has used so far. Whatever its provider counts, the
// cached tokens are part of the input, and a total that is left out is the input
// and the output.
func (r *replyEvents) used(usage models.Usage) {
	usage.CacheReadTokens = min(usage.CacheReadTokens, usage.InputTokens)
	usage.CacheWriteTokens = min(usage.CacheWriteTokens, usage.InputTokens-usage.CacheReadTokens)
	usage.TotalTokens = cmp.Or(usage.TotalTokens, usage.InputTokens+usage.OutputTokens)
	r.usage = usage
	r.add(models.ModelEvent{Kind: models.ModelEventKindUsage, Usage: usage})
}

// done completes the reply.
func (r *replyEvents) done(stop models.StopReason) {
	r.add(models.ModelEvent{Kind: models.ModelEventKindDone, StopReason: stop, Usage: r.usage, Model: r.model})
	r.finished = true
}

// stopWords are the words by which a wire API says that a reply is whole, with
// what each means.
type stopWords struct {
	api   string
	whole map[string]models.StopReason
}

// read is why a reply stopped, by its provider's word. No word is the end of
// the Turn. A word that is not one of a whole reply says that the provider
// broke it off, such as for a filter or a call it could not read, so the reply
// failed: what came of it is no answer.
//
// [FAILURE-CLASS] a word nobody knows is a failure too, or a new one would pass a broken reply off as an answer.
func (w stopWords) read(word string) (models.StopReason, error) {
	if word == "" {
		return models.StopReasonEndTurn, nil
	}
	stop, ok := w.whole[word]
	if !ok {
		return "", Failure{Message: w.api + " ended the reply: " + word, Code: word}
	}
	return stop, nil
}

// take is what Decode returns: the events added since the last take, whether
// the reply is complete, and err.
func (r *replyEvents) take(err error) ([]models.ModelEvent, bool, error) {
	events := r.queue
	r.queue = nil
	return events, r.finished, err
}

// readEvent reads the JSON of one event into chunk.
//
// [SECURITY] the text says nothing of the event, which may hold any part of the conversation; why it does not parse is the cause.
func readEvent(data string, chunk any) error {
	if err := json.Unmarshal([]byte(data), chunk); err != nil {
		failure := protocolFailure("the provider sent an event that does not parse")
		failure.Cause = err
		return failure
	}
	return nil
}

// artifactJSON is a reasoning artifact or a signature made here. It holds
// strings and booleans alone, which always encode.
func artifactJSON(artifact any) []byte {
	encoded, _ := json.Marshal(artifact)
	return encoded
}
