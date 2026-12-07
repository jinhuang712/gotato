package postoffice

import (
	"slices"

	"github.com/jinhuang712/gotato/core"
)

// NoticeModelChanged is the kind of the notice that tells a model it took a
// conversation over from another.
const NoticeModelChanged = "model_changed"

// Writer says which unit writes a kind of notice.
type Writer string

// The units that write notices.
const (
	// WriterRuntime is the runtime, whose kinds are reserved.
	WriterRuntime Writer = "runtime"
	// WriterHarness is the harness, through an Office.
	WriterHarness Writer = "harness"
)

// Row is one kind of notice in the table: who writes it and what triggers it.
type Row struct {
	// Kind is the notice's kind, as the Record and the Context name it.
	Kind string
	// Writer is the unit that writes it.
	Writer Writer
	// Event is the kind of Event that triggers the notice. It is empty when a
	// condition with no Event of its own does.
	Event core.EventKind
	// When says which Events of that kind trigger the notice, or the
	// condition that does when Event is empty.
	When string
}

// table lists every kind of notice a model of the harness is sent, the
// runtime's own included, so one place names them all.
var table = []Row{
	{
		Kind: core.NoticeContinue, Writer: WriterRuntime, Event: core.EventKindReplyEnded,
		When: "the reply was cut at the output limit before it acted",
	},
	{
		Kind: core.NoticeTimeAway, Writer: WriterRuntime,
		When: "a message starts a Run after 30 minutes idle",
	},
	{
		Kind: NoticeModelChanged, Writer: WriterHarness,
		When: "the model of the Run about to start is not the one that wrote the replies above",
	},
}

// Table returns every kind of notice, in the order the table lists them.
func Table() []Row {
	return slices.Clone(table)
}

// ModelChanged builds the letter that tells the model of the Run about to
// start that another model wrote the replies above it. wrote is the model
// that wrote them, empty when the Session has no reply yet, and now is the
// model of the Run. It reports false when the two are the same or no model
// wrote a reply, since nothing changed.
func ModelChanged(sessionID, wrote, now string) (Letter, bool) {
	if wrote == "" || wrote == now {
		return Letter{}, false
	}
	text := "The model answering this conversation changed from " + wrote + " to " + now +
		". The replies above were written by " + wrote + ", which was shown the results of its tool calls in full; " +
		"a result may be shown differently now."
	return Letter{SessionID: sessionID, Kind: NoticeModelChanged, Text: text}, true
}
