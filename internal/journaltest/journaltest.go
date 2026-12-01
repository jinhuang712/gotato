// Package journaltest holds what the tests of record and of store share: they
// write to a Transcript the way a live Session does, a Message and then the
// Event that stores it, and read back what was written.
//
// It is a test tool: no shipped package imports it outside its tests.
package journaltest

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/record"
	"github.com/jinhuang712/gotato/store"
	"github.com/jinhuang712/gotato/testkit"
)

// Journaled is what a Record and a Writer both are: a Transcript that keeps the
// Events a live Session writes.
type Journaled interface {
	gotato.Transcript
	gotato.Journal
}

// Header returns the Header of an Event that names no Session and no Run.
func Header() gotato.Header { return gotato.NewHeader("", "", 0) }

// MessageEvent is the Event that carries a Message into the Transcript.
func MessageEvent(message models.Message) gotato.Event {
	switch {
	case message.Role == models.RoleUser:
		return gotato.MessageCommitted{Header: Header(), Message: message, Source: gotato.MessageSourcePrompt}
	case message.Role == models.RoleToolResult && message.ToolResult != nil:
		return gotato.ToolResultCommitted{Header: Header(), Message: message, CallID: message.ToolResult.CallID, Status: message.ToolResult.Status}
	default:
		return gotato.ReplyEnded{Header: Header(), Message: message, StopReason: message.StopReason, ToolCalls: len(message.ToolCalls)}
	}
}

// Commit puts a Message in the Transcript and writes the Event that stores it,
// as a live Session does, and returns the numbered Events written.
func Commit(t *testing.T, j Journaled, message models.Message) []gotato.Event {
	t.Helper()
	if err := j.Append(message); err != nil {
		t.Fatal(err)
	}
	events, err := j.Write(context.Background(), []gotato.Event{MessageEvent(message)})
	if err != nil {
		t.Fatal(err)
	}
	return events
}

// KindsOf returns the kinds of events, in order.
func KindsOf(events []gotato.Event) []gotato.EventKind {
	out := make([]gotato.EventKind, len(events))
	for i, event := range events {
		out[i] = event.Kind()
	}
	return out
}

// StoredKinds returns the kinds of the Events the store holds for the Record
// after a number.
func StoredKinds(t *testing.T, st store.Records, id string, after uint64) []gotato.EventKind {
	t.Helper()
	events, err := store.StoredEvents(context.Background(), st, id, after, 0)
	if err != nil {
		t.Fatal(err)
	}
	return KindsOf(events)
}

// RunSession runs one Prompt of a Session over the Record, with the model and
// the demo echo Tool, and returns its result.
func RunSession(t *testing.T, s *record.Record, model models.Model, prompt string) gotato.RunResult {
	t.Helper()
	agent, err := gotato.NewSession(
		context.Background(),
		gotato.WithModel(model),
		gotato.WithTranscript(s),
		gotato.WithTools(testkit.DemoEchoTool()),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	result, err := agent.Prompt(context.Background(), models.UserMessage(prompt))
	if err != nil {
		t.Fatal(err)
	}
	return result
}
