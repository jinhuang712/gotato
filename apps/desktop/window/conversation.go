package window

import (
	"cmp"
	"context"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/client"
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

// feed is what one follow of a conversation read and the UI thread has not
// taken yet. The goroutine that reads the Daemon fills it.
type feed struct {
	mu    sync.Mutex
	inbox []core.Event
	// waiting says the UI thread is asked to take the inbox.
	waiting bool
	// reading says the inbox is still a history being read, which shows only
	// once it is whole, and anew that it starts a Record from its first Event.
	reading, anew bool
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

// OpenSession brings the Session requested by the CLI into view, even if
// the window was inspecting Context. Call it on the UI thread.
func (a *App) OpenSession(id string) {
	// What went wrong before the window opened is not read yet.
	problem := a.problem.Peek()
	a.open(id)
	a.problem.Set(problem)
}

// open shows the conversation of a Session and follows it.
func (a *App) open(id string) {
	a.collapseInspection()
	a.settingsShown.Set(false)
	a.closeWorkspace()
	a.closeSearch()
	a.focusComposer()
	a.choose(id)
}

// choose makes a conversation the one the window shows, under Settings or
// whatever else is in its place, and follows it.
func (a *App) choose(id string) {
	a.problem.Set("")
	a.pickedModel.Set("")
	a.pickedEffort.Set("")
	if a.cfg.Backend != nil {
		a.followNow(id)
	}
	a.selected.Set(id)
}

// follow starts to read the conversation's Events, until its stop is called.
// They reach the UI thread in batches, so that a burst of deltas redraws
// once, and the history in one batch, so that a long conversation opens whole.
func (a *App) follow(cv *conversation) {
	ctx, stop := context.WithCancel(a.ctx)
	f := &feed{reading: true, anew: true}
	cv.stop, cv.feed = stop, f
	cv.read.Set(false)
	// post runs fn on the UI thread unless the conversation was let go since.
	post := func(fn func()) {
		a.cfg.Post(func() {
			if cv.feed == f {
				fn()
			}
		})
	}
	deliver := func(change func()) {
		if f.deliver(change) {
			post(func() {
				cv.drain(f)
				a.letGo(cv.id)
			})
		}
	}
	go func() {
		err := a.cfg.Backend.Watch(ctx, cv.id, Watcher{
			Apply:    func(e core.Event) { deliver(func() { f.inbox = append(f.inbox, e) }) },
			CaughtUp: func() { deliver(func() { f.reading = false }) },
			Reset:    func() { deliver(func() { f.inbox, f.reading, f.anew = nil, true, true }) },
			Link: func(up bool) {
				post(func() { cv.down.Set(!up) })
				if !up {
					// What came of the history shows while the Daemon is away.
					deliver(func() { f.reading = false })
				}
			},
		})
		if err != nil && ctx.Err() == nil {
			post(func() { a.unfollowed(cv, err) })
		}
	}()
}

// deliver changes the feed and reports whether to ask the UI thread to take
// it: once, however many changes come before it does, and not while the
// history is being read.
func (f *feed) deliver(change func()) (ask bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
	ask = !f.waiting && !f.reading
	f.waiting = f.waiting || ask
	return ask
}

// take empties the feed. ok is false while the history is being read, and
// nothing is taken then.
func (f *feed) take() (events []core.Event, anew, ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.waiting = false
	if f.reading {
		return nil, false, false
	}
	events, anew = f.inbox, f.anew
	f.inbox, f.anew = nil, false
	return events, anew, true
}

// freshTimeline drops the inspection and reply counts tied to the old history.
// The caller publishes the new timeline once any replay is complete.
func (cv *conversation) freshTimeline() *timeline.State {
	cv.replyOutput = replyOutput{}
	cv.history = contextHistory{revision: cv.history.revision + 1}
	cv.contextMessages = nil
	cv.budget = segmentBudget{}
	return timeline.New()
}

// drain folds what the feed holds into the state, on the UI thread, and
// tells what shows the state that it changed.
func (cv *conversation) drain(f *feed) {
	events, anew, ok := f.take()
	if !ok {
		return
	}
	state, ran := cv.live.Peek(), false
	if anew {
		state = cv.freshTimeline()
	}
	for _, e := range events {
		cv.applyEvent(state, e)
	}
	if !anew {
		ran = cv.happened(events)
	}
	// [CONCURRENCY] Publishing an empty timeline first would trigger a preview during an active Run.
	if anew {
		cv.live.Set(state)
	}
	if ran || state.Run().Running {
		// The conversation goes on as it stands, wherever its message was sent.
		cv.version.Set("")
	}
	if !anew && len(events) > 0 {
		cv.live.Notify()
	}
	cv.read.Set(true)
}

// happened follows what Events that are not a replay say beside the timeline: a
// compaction that ended takes the refusal of an earlier one away. It reports
// whether a Run started.
func (cv *conversation) happened(events []core.Event) (ran bool) {
	for _, e := range events {
		switch e.Kind() {
		case core.EventKindRunStarted:
			ran = true
		case core.EventKindCompactionEnded:
			cv.clearRefusedCompaction()
		}
	}
	return ran
}

func (cv *conversation) applyEvent(state *timeline.State, e core.Event) {
	head := state.Head()
	changed := state.Apply(e)
	// SegmentClosed advances the head without changing the visible timeline.
	if state.Head() != head || e.Head().Number == 0 {
		cv.history.apply(e)
	}
	if changed {
		if reply, ok := e.(core.ReplyEnded); ok {
			cv.replyOutput = replyOutput{reply.RunID, reply.Turn, reply.Message.Usage.OutputTokens}
		}
	}
}

// send takes the composer's text as the next message.
func (a *App) send(kind string) {
	text := a.draft.Peek()
	a.draft.Set("")
	a.focusComposer()
	a.submit(kind, text)
}

// submit sends one message: the first message of a new conversation creates
// its Session, a message during a Run is queued as kind, and any other
// starts a Run, in place of an earlier message when the person picked one.
func (a *App) submit(kind, text string) {
	if a.cfg.Backend == nil || strings.TrimSpace(text) == "" {
		return
	}
	a.problem.Set("")
	cv := a.conv()
	files, shown := a.carried(text), namedIn(text, a.handing.files.Peek())
	text = said(text)
	if len(files) > 0 {
		a.handing.sent[strings.TrimSpace(text)] = shown
	}
	prompt := contract.Prompt{Text: text, Model: a.model(), Effort: a.effort(), Attachments: files}
	if back := a.back.Peek(); cv != nil && back.key != "" {
		a.stayHere()
		cv.stands.sending = true
		go a.promptBack(cv, prompt, back)
		return
	}
	if cv != nil && cv.state().Run().Running {
		cv.scrollToEnd()
		cv.inOrder(func() { a.queue(cv, contract.Message{Kind: kind, Text: text, Attachments: files}) })
		return
	}
	if cv == nil {
		go a.begin(a.workspace.Peek(), prompt, a.started.Peek())
		return
	}
	cv.stands.sending = true
	prompt.After = string(ui.Untrack(cv.shown).Last)
	cv.inOrder(func() { a.prompt(cv, kind, prompt) })
}

// begin creates a Session in workspace and starts its first Run. started is
// the new conversation the message was sent in. It runs off the UI thread.
func (a *App) begin(workspace string, p contract.Prompt, started int) {
	info, err := a.cfg.Backend.NewSession(a.ctx, contract.NewSession{Workspace: workspace})
	if err != nil {
		a.cfg.Post(func() {
			delete(a.handing.sent, strings.TrimSpace(p.Text))
			a.giveBack(unsent{text: p.Text, files: p.Attachments, why: notSent(err)})
		})
		return
	}
	answered := make(chan struct{})
	defer close(answered)
	a.cfg.Post(func() {
		a.sessions.Set(append([]contract.SessionInfo{info}, a.sessions.Peek()...))
		a.followNow(info.ID)
		a.convs[info.ID].lastSent = answered
		if a.selected.Peek() == "" && a.started.Peek() == started {
			a.choose(info.ID)
		}
	})
	err = a.cfg.Backend.Prompt(a.ctx, info.ID, p)
	a.cfg.Post(func() { a.sent(info.ID, p.Text, p.Attachments, err) })
}

// prompt starts a Run of the conversation. When one goes that the window has
// not read of yet, the message is queued for it as kind. It runs off the UI
// thread.
func (a *App) prompt(cv *conversation, kind string, p contract.Prompt) {
	err := a.cfg.Backend.Prompt(a.ctx, cv.id, p)
	if client.IsCode(err, string(models.CodeBusy)) {
		a.queue(cv, contract.Message{Kind: kind, Text: p.Text, Attachments: p.Attachments})
		return
	}
	a.cfg.Post(func() { a.sent(cv.id, p.Text, p.Attachments, err) })
}

// inOrder runs send, which sends a message of the conversation, off the UI
// thread and after the Daemon answered the ones before it, so that it takes
// them in the order the person sent them.
func (cv *conversation) inOrder(send func()) {
	before, done := cv.lastSent, make(chan struct{})
	cv.lastSent = done
	go func() {
		defer close(done)
		if before != nil {
			<-before
		}
		send()
	}()
}

// queue queues a message for the Run in flight. It runs off the UI thread.
func (a *App) queue(cv *conversation, m contract.Message) {
	sent, err := a.cfg.Backend.Send(a.ctx, cv.id, m)
	a.cfg.Post(func() {
		if err == nil && sent.Queued {
			cv.live.Peek().NoteQueued(models.MessageID(sent.MessageID), cmp.Or(sent.Text, m.Text))
			cv.live.Notify()
		}
		a.sent(cv.id, m.Text, m.Attachments, err)
	})
}

// sent records how a message went: a refused one goes back to the person.
func (a *App) sent(id, text string, files []contract.Attachment, err error) {
	cv := a.convs[id]
	switch {
	case cv == nil:
	case err == nil:
		cv.problem.Set("")
		a.dropSent()
	default:
		a.giveBack(unsent{session: id, text: text, files: files, why: a.refused(cv, text, err)})
	}
}

// refusedWhys are the words for a message over a limit, by the end of the
// runtime's message.
// [WORKAROUND] the error has one code for both limits; it goes once the error names the limit.
var refusedWhys = map[string]string{
	"buffer is full":                    "too many messages are waiting",
	"is over the maximum Message bytes": "the text is too long",
}

// failedToSend says that a message was not sent.
const failedToSend = "The message was not sent"

// notSent says that a message was not sent, and why.
func notSent(err error) string {
	for end, words := range refusedWhys {
		if strings.HasSuffix(err.Error(), end) {
			return sentence(failedToSend + ": " + words)
		}
	}
	return problemOf(failedToSend, err)
}

// refused takes note that the Daemon refused a message, and returns why, or
// "" when the line over the composer already says what to do.
func (a *App) refused(cv *conversation, text string, err error) string {
	delete(a.handing.sent, strings.TrimSpace(text))
	cv.stands.sending = false
	if a.unconnected() && client.IsCode(err, contract.CodeNoKey) {
		return ""
	}
	return notSent(err)
}

// abort stops the Run in flight of the open conversation. One stop of a Run
// is one request: a further press while that Run is stopping asks the Daemon
// for nothing, unless the Daemon refused the first.
func (a *App) abort() {
	cv := a.conv()
	if cv == nil || a.cfg.Backend == nil {
		return
	}
	run := cv.live.Peek().Run()
	if run.Running && run.ID != "" && cv.stopAsked == run.ID {
		return
	}
	cv.stopAsked = run.ID
	go func() {
		if err := a.cfg.Backend.Abort(a.ctx, cv.id); err != nil {
			a.cfg.Post(func() {
				cv.problem.Set(problemOf("The task could not be stopped", err))
				// The stop did not reach the Run, so the next press asks again.
				cv.stopAsked = ""
			})
		}
	}()
}
