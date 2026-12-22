package window

import (
	"context"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// conversation is one Session the person opened or that runs: the state its
// Events fold into, and what the person did to its view. The window follows its Events
// while it shows or runs, and lets its state go after. Its fields are read
// and written on the UI thread.
type conversation struct {
	id string
	// stop ends the follow of its Events, and feed is what that follow
	// delivers. feed is nil while the conversation is let go.
	stop context.CancelFunc
	feed *feed
	// live holds the state the Events fold into. The state changes in place,
	// so what changes it tells the signal, and a view reads it with state.
	live *ui.Signal[*timeline.State]
	// replyOutput arrives before the ledger's TurnEnded usage.
	replyOutput replyOutput
	history     contextHistory
	// contextMessages is the last inspection that the Context view loaded.
	contextMessages *requestMessages
	// budget is the segment budget the Context view read last.
	budget segmentBudget
	// helpers is what its sub-agents used, as the Cost view last read it.
	helpers *ui.Signal[helperCost]
	// servers is the MCP servers as the conversation had them when their page
	// was last open.
	servers []contract.SessionMCPServer
	// read says the history was read, and the conversation can show.
	read *ui.Signal[bool]

	// list is the stream's list, once the view made it. place is where the
	// list was scrolled to, which the list of a later view starts at, and
	// atEnd says the list showed its end when it was last seen: such a
	// conversation opens at its end again, whatever came since.
	list  *ui.ListElement[string, string]
	place *ui.ScrollState
	atEnd bool
	// stands moves the list by itself.
	stands *standing
	// version is the message whose version of the conversation the person
	// looks at, and "" for the conversation as it stands.
	version *ui.Signal[models.MessageID]
	// found is the row the find field went to, and spot its current match
	// and what it looks for, once the view made it, which the texts that
	// mark their matches follow.
	found *ui.Signal[foundRow]
	spot  *ui.Memo[findSpot]
	// theme is the look of the replies' Markdown, once the view made it.
	theme *markdown.Theme
	// open holds the items the person unfolded, by their ID, and held those
	// whose fold the person turned and that still move.
	open *ui.Set[string]
	held map[string]bool
	// down says the connection to the Daemon dropped.
	down *ui.Signal[bool]
	// problem is what the last message could not do, shown over the composer.
	problem *ui.Signal[string]
	// refusedCompaction is why the Daemon refused the last compaction the
	// person asked for, shown in the compaction panel of the Context view.
	refusedCompaction *ui.Signal[string]
	// oldSettings is the Run in flight that goes on with the settings from
	// before a change, and empty while there is none.
	oldSettings *ui.Signal[models.RunID]
	// stopAsked is the Run the person asked to stop, which is asked once.
	stopAsked models.RunID
	// lastSent is closed once the Daemon answered the last message the person
	// sent. It is nil before the first.
	lastSent chan struct{}
	// dismissed is how many of the dropped messages the person was shown and
	// put away.
	dismissed int
}

// newConversation returns the conversation of a Session with no Event yet.
func newConversation(id string, stop context.CancelFunc) *conversation {
	return &conversation{
		id: id, stop: stop, live: ui.NewSignal(timeline.New()), read: ui.NewSignal(true), open: ui.NewSet[string](), place: ui.NewScrollState(), atEnd: true, stands: newStanding(), version: ui.NewSignal(models.MessageID("")), found: ui.NewSignal(foundRow{}),
		held: map[string]bool{}, down: ui.NewSignal(false), problem: ui.NewSignal(""), refusedCompaction: ui.NewSignal(""), oldSettings: ui.NewSignal(models.RunID("")), helpers: ui.NewSignal(helperCost{}),
	}
}

// state is what the conversation's Events folded into so far. A binding
// that calls it runs again after every Event.
func (cv *conversation) state() *timeline.State { return cv.live.Get() }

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
	if cv.list != nil {
		cv.list.HoldPlace()
	}
}

// scrollToEnd shows the end of the conversation, and follows it from then on.
func (cv *conversation) scrollToEnd() {
	cv.stands.followEnd()
}

// conv returns the open conversation, or nil for a new one with no Session
// yet. A binding that calls it follows which one is open.
func (a *App) conv() *conversation {
	return a.convs[a.selected.Get()]
}

// convID is the ID of the open conversation, and "" while none is open. It
// is the key what shows one conversation is made anew by.
func (a *App) convID() string {
	if cv := a.conv(); cv != nil {
		return cv.id
	}
	return ""
}

// focusComposer puts the keyboard in the composer.
func (a *App) focusComposer() {
	if a.composer != nil {
		a.composer.Focus()
	}
}
