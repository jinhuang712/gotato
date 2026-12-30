package window

import (
	"context"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// conversation is one Session the person opened or that runs: the state its
// Events fold into, and what the person did to its view. The window follows its Events
// while it shows or runs, and lets its state go after. Its fields are read
// and written on the UI thread.
type conversation struct {
	// line is what the person sends it, in order.
	*line

	id string
	// firstFolder is where the conversation began, before its first change of place.
	firstFolder *string
	// listed reports whether the list says that it runs.
	listed func() bool
	// sends are the messages sent from here whose arrival its Events may show.
	sends *submissions
	// onQueued links a queued request to its MessageID, and onDropped clears a
	// dropped queued message's pending attachment entry.
	onQueued  func(request string, message models.MessageID)
	onDropped func(message models.MessageID)
	// stop ends the follow of its Events, and feed is what that follow
	// delivers. feed is nil while the conversation is not followed: it is let go,
	// or the follow ended with an error.
	stop context.CancelFunc
	feed *feed
	// live holds the state the Events fold into. The state changes in place,
	// so what changes it tells the signal, and a view reads it with state.
	live *ui.Signal[*timeline.State]
	// lastModelRun is the last Run to show a thought, call or reply.
	// Its opening mark stays off even if the item later goes away.
	lastModelRun models.RunID
	// contextMessages is the last inspection that the Context view loaded.
	contextMessages *requestMessages
	// budget is the segment budget the Context view read last.
	budget segmentBudget
	// helpers are its sub-agents as the Daemon last listed them, nil until they are
	// first asked for, and convs the conversations theirs are among, nil outside
	// the window.
	helpers *mirror[[]contract.Helper]
	convs   *conversations
	// servers is the MCP servers as the conversation has them, nil until their
	// page first opened.
	servers *ownServers
	// read says the history was read, and the conversation can show.
	read *ui.Signal[bool]

	// place is where the person left the stream, which its next showing starts
	// from, and view the stream while it shows, or nil.
	place *streamPlace
	view  *streamView
	// version is the message whose version of the conversation the person
	// looks at, and "" for the conversation as it stands.
	version *ui.Signal[models.MessageID]
	// open holds the items the person unfolded, by their ID, and held those
	// whose fold the person turned and that still move.
	open *ui.Set[string]
	held map[string]bool
	// down says the connection to the Daemon dropped.
	down *ui.Signal[bool]
	// unread is why its follow ended, while it holds the history that this left,
	// and "" otherwise.
	unread *ui.Signal[string]
	// problem is what the last message could not do, shown over the composer.
	problem *ui.Signal[string]
	// refusedCompaction is why the Daemon refused the last compaction the
	// person asked for, shown in the compaction panel of the Context view.
	refusedCompaction *ui.Signal[string]
	// oldSettings is the Run in flight that goes on with the settings from
	// before a change, and empty while there is none.
	oldSettings *ui.Signal[models.RunID]
	// stopAsked is the Run the person asked to stop, which is asked once.
	stopAsked *ui.Signal[models.RunID]
}

// streamPlace is where the person left the stream of a conversation, kept from
// one showing of it to the next.
type streamPlace struct {
	// scroll is where the list was scrolled to. atEnd says it showed its end:
	// such a conversation opens at its end again, whatever came since.
	scroll *ui.ScrollState
	atEnd  bool
	// top is the message that has the room to stand at the top of the view.
	top *ui.Signal[string]
	// stands says the stream stands at that message, or is on its way there: it
	// put it at the top, and did not follow work past the view since. Else the
	// stream is at its end, and one who scrolls up to the message reads there.
	stands bool
	// newest is the last message of the person that was seen, and seen says the
	// stream showed before, so that another one arrived since.
	newest string
	seen   bool
	// sending says the person sent a message that has not arrived: it goes to
	// the top wherever they scrolled.
	sending bool
	// before is where the person left the conversation as it stands for another
	// version.
	before spot
}

// newStreamPlace returns the place of a stream that never showed.
func newStreamPlace() *streamPlace {
	return &streamPlace{scroll: ui.NewScrollState(), atEnd: true, top: ui.NewSignal("")}
}

// newConversation returns the conversation of a Session with no Event yet.
func newConversation(id string, stop context.CancelFunc) *conversation {
	return &conversation{
		line: &line{}, id: id, listed: func() bool { return false }, stop: stop, sends: newSubmissions(ui.NewSignalFunc[[]unsent](nil, nil)),
		live: ui.NewSignal(timeline.New()), read: ui.NewSignal(true), down: ui.NewSignal(false), unread: ui.NewSignal(""),
		open: ui.NewSet[string](), held: map[string]bool{},
		place:   newStreamPlace(),
		version: ui.NewSignal(models.MessageID("")), oldSettings: ui.NewSignal(models.RunID("")),
		problem: ui.NewSignal(""), refusedCompaction: ui.NewSignal(""), stopAsked: ui.NewSignal(models.RunID("")),
	}
}

// stopping reports whether the person already asked to stop the Run in flight.
func (cv *conversation) stopping() bool {
	run := cv.run()
	return run.Running && run.ID != "" && cv.stopAsked.Get() == run.ID
}

// state is what the conversation's Events folded into so far. A binding
// that calls it runs again after every Event.
func (cv *conversation) state() *timeline.State { return cv.live.Get() }

// run is the Run in flight, or the last one. Whether one goes is the list's to
// say while the history is one that a follow left as it ended, since no Event
// can end that Run any more. A binding that calls it follows the conversation,
// and the list then.
func (cv *conversation) run() timeline.Run {
	run := cv.state().Run()
	if cv.unread.Get() == "" {
		return run
	}
	goes := cv.listed()
	if goes && !run.Running {
		// A Run the history knows nothing of.
		return timeline.Run{Running: true, Activity: timeline.ActivityWaitingModel}
	}
	run.Running = goes
	return run
}

// rows are the rows of the stream, of the version the person looks at. A
// binding that calls it follows the conversation.
func (cv *conversation) rows() []streamRow {
	run := cv.run()
	return cv.withSettingsNote(streamRows(cv.withCompacting(cv.shown().Items, run), run, cv.spawned), run)
}

// toggle opens or closes the fold of an item, as the person clicked it,
// and keeps the reader's place while it moves.
func (cv *conversation) toggle(key string) {
	cv.open.Toggle(key)
	cv.held[key] = true
	cv.holdPlace()
}

// holdPlace keeps the row under the pointer where it is while the rows
// around it change height.
func (cv *conversation) holdPlace() {
	if cv.view != nil {
		cv.view.list.HoldPlace()
	}
}

// scrollToEnd shows the end of the conversation, and follows it from then on.
func (cv *conversation) scrollToEnd() {
	if cv.view != nil {
		cv.view.followEnd()
	}
}
