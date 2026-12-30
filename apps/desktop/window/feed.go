package window

import (
	"context"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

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

// follow starts to read the conversation's Events, until its stop is called.
// They reach the UI thread in batches, so that a burst of deltas redraws
// once, and the history in one batch, so that a long conversation opens whole.
func (c *conversations) follow(cv *conversation, backend Backend) {
	ctx, stop := context.WithCancel(c.daemon.ctx)
	f := &feed{reading: true, anew: true}
	cv.stop, cv.feed = stop, f
	// What an ended follow left shows until the new one has read the history.
	cv.read.Set(cv.cut())
	// post runs fn on the UI thread unless the conversation was let go since.
	post := func(fn func()) {
		c.daemon.post(func() {
			if cv.feed == f {
				fn()
			}
		})
	}
	deliver := func(change func()) {
		if f.deliver(change) {
			post(func() {
				cv.drain(f)
				c.letGo(cv.id)
			})
		}
	}
	go func() {
		err := backend.Watch(ctx, cv.id, Watcher{
			Apply:    func(e core.Event) { deliver(func() { f.inbox = append(f.inbox, e) }) },
			CaughtUp: func() { deliver(func() { f.reading = false }) },
			Reset:    func() { deliver(func() { f.inbox, f.reading, f.anew = nil, true, true }) },
			Link: func(up bool) {
				post(func() { cv.down.Set(!up) })
				if !up {
					deliver(f.interrupted)
				}
			},
		})
		if err != nil && ctx.Err() == nil {
			post(func() { c.unfollowed(cv, err) })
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

// interrupted takes note that the Daemon is away: what came of the history shows
// meanwhile. Where nothing came of it yet, what the window showed before stays.
func (f *feed) interrupted() { f.reading = f.reading && len(f.inbox) == 0 }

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

// freshTimeline drops what is tied to the old history, all but what the person
// was told of the messages that were dropped, which no Event brings back. The
// caller publishes the new timeline once any replay is complete.
func (cv *conversation) freshTimeline() *timeline.State {
	cv.contextMessages = nil
	cv.budget = segmentBudget{}
	return timeline.Renew(cv.live.Peek())
}

// drain folds what the feed holds into the state, on the UI thread, and
// tells what shows the state that it changed.
func (cv *conversation) drain(f *feed) {
	events, anew, ok := f.take()
	if !ok {
		return
	}
	if anew {
		cv.startOver(events)
	} else {
		cv.goOn(events)
	}
	cv.unread.Set("")
	cv.read.Set(true)
}

// foldEvents remembers the original folder and which Run last showed model
// work. The same path handles live events and a history read on reconnect.
func (cv *conversation) foldEvents(state *timeline.State, events []core.Event) {
	var modelRun models.RunID
	for _, e := range events {
		if notice, ok := e.(core.NoticeCommitted); ok && cv.firstFolder == nil {
			cv.noteFolder(notice)
		}
		before := len(state.Items())
		state.Apply(e)
		if items := state.Items(); len(items) > before && items[before].OfModel() {
			modelRun = state.Run().ID
		}
	}
	// A replay may omit a live delta. Older Runs must not reopen this one.
	if modelRun != "" && modelRun == state.Run().ID {
		cv.lastModelRun = modelRun
	}
}

func (cv *conversation) noteFolder(e core.NoticeCommitted) {
	if e.Message.Notice == nil || e.Message.Notice.Kind != contract.LetterWorkspaceContext {
		return
	}
	for fact := range wording.Facts(e.Message) {
		if fact.Place != nil {
			cv.firstFolder = &fact.Place.Folder
			return
		}
	}
}

// startOver shows a history that was read anew, from its first Event.
func (cv *conversation) startOver(history []core.Event) {
	state := cv.freshTimeline()
	cv.firstFolder = nil
	cv.foldEvents(state, history)
	state.PutAwayPast()
	cv.sends.heard(history)
	cv.trackQueuedMessages(history)
	// [CONCURRENCY] Publishing an empty timeline first would trigger a preview during an active Run.
	cv.live.Set(state)
	if state.Run().Running {
		cv.leaveVersion()
	}
}

// goOn shows what happened since.
func (cv *conversation) goOn(events []core.Event) {
	state := cv.live.Peek()
	cv.foldEvents(state, events)
	cv.sends.heard(events)
	cv.trackQueuedMessages(events)
	if ran := cv.happened(events); ran || state.Run().Running {
		cv.leaveVersion()
	}
	if len(events) > 0 {
		cv.live.Notify()
	}
}

// trackQueuedMessages links queued requests to MessageIDs and removes dropped
// entries idempotently across both live batches and reconnect replays.
func (cv *conversation) trackQueuedMessages(events []core.Event) {
	for _, e := range events {
		switch e := e.(type) {
		case core.MessageQueued:
			if cv.onQueued != nil {
				cv.onQueued(e.RequestID, e.Message.ID)
			}
		case core.MessageDropped:
			if cv.onDropped != nil {
				cv.onDropped(e.MessageID)
			}
		}
	}
}

// leaveVersion shows the conversation as it stands. A Run goes on with that,
// wherever its message was sent.
func (cv *conversation) leaveVersion() { cv.version.Set("") }

// happened follows what Events that are not a replay say beside the timeline: a
// compaction that ended takes the refusal of an earlier one away. It reports
// whether a Run started.
func (cv *conversation) happened(events []core.Event) (ran bool) {
	for _, e := range events {
		switch e.(type) {
		case core.RunStarted:
			ran = true
		case core.CompactionEnded:
			cv.clearRefusedCompaction()
		}
	}
	return ran
}

// followRunning follows every conversation the list says is running, also one
// the person never opened, and lets each go once it neither shows nor runs. One
// whose follow ended during a Run is followed again as the list says that the Run
// is over, too, for how it ended.
func (a *App) followRunning() {
	if show := a.cfg.SetRunning; show != nil {
		ui.Watch(a.anyRunning, func(running, _ bool) { show(running) })
	}
	ui.WatchFunc(a.convs.sessions.Get, func(list, prev []contract.SessionInfo) {
		for _, s := range list {
			if s.Running || a.convs.leftRunning(s.ID) {
				a.convs.followNow(s.ID)
			}
		}
		for id := range a.convs.byID {
			a.convs.letGo(id)
		}
		a.rescueMissingDrafts(list, prev)
	}, nil)
}

// followNow follows a conversation that is not followed yet, and makes it
// when the window has none: as the person opens it, or as the list says it
// runs while the person never opened it.
func (c *conversations) followNow(id string) {
	backend, ok := c.daemon.reach()
	if !ok {
		return
	}
	cv, ok := c.byID[id]
	if !ok {
		cv = newConversation(id, func() {})
		cv.listed, cv.sends, cv.onQueued, cv.onDropped = func() bool { return c.listedRunning(id) }, c.sends, c.onQueued, c.onDropped
		c.adopt(cv)
		c.byID[id] = cv
		bump(c.followed)
	}
	if cv.feed == nil {
		c.follow(cv, backend)
	}
}

// letGo ends the follow of a conversation that neither shows nor runs, by its
// Events and by the list, and drops its history, which the Daemon keeps. What
// the person did to its view stays, so it comes back as it was left. A history
// that is not followed any more says nothing of whether the conversation runs.
func (c *conversations) letGo(id string) {
	cv := c.byID[id]
	if cv == nil || c.selected.Peek() == id || cv.started(c.selected.Peek()) {
		return
	}
	if cv.feed == nil && !cv.cut() || cv.feed != nil && c.goesOn(cv) {
		return
	}
	c.keepAgentEnd(cv)
	cv.release()
}

// goesOn reports whether there is more to come of a conversation that is
// followed: its history, or the rest of a Run.
func (c *conversations) goesOn(cv *conversation) bool {
	return !cv.read.Peek() || cv.live.Peek().Run().Running || ui.Untrack(func() bool { return c.listedRunning(cv.id) })
}

// cut reports whether the conversation holds the history of a follow that ended
// with an error.
func (cv *conversation) cut() bool { return cv.unread.Peek() != "" }

// leftRunning reports whether the window holds a conversation whose follow ended
// during a Run.
func (c *conversations) leftRunning(id string) bool {
	cv := c.byID[id]
	return cv != nil && cv.cut() && cv.live.Peek().Run().Running
}

// listedRunning reports whether the Daemon says a conversation is running.
func (c *conversations) listedRunning(id string) bool {
	s, _ := c.session(id)
	return s.Running
}

// release ends the follow of a conversation and drops its history, with what was
// wrong with either.
func (cv *conversation) release() {
	cv.unfollow()
	cv.unread.Set("")
	cv.live.Set(cv.freshTimeline())
}

// unfollow ends the follow of a conversation, which then has no connection that
// could be down. followNow follows it again.
func (cv *conversation) unfollow() {
	cv.stop()
	cv.feed = nil
	cv.down.Set(false)
}

// followCut follows the open conversation again when its follow ended with an
// error, once there is a Daemon to ask.
func (c *conversations) followCut() {
	if cv := c.byID[c.selected.Peek()]; cv != nil && cv.cut() {
		c.followNow(cv.id)
	}
}

// unfollowed takes the error that ended the follow of a conversation. One that
// is deleted is let go for good. Else the open one keeps the history it shows
// and says it, and any other is let go without a word. Either is followed again
// as it opens, as the list changes while it runs, or as the window has a Daemon
// again.
func (c *conversations) unfollowed(cv *conversation, err error) {
	if client.LossOf(err) == client.LossSession {
		c.deleted(cv.id)
		return
	}
	if c.selected.Peek() != cv.id {
		cv.release()
		return
	}
	cv.unfollow()
	cv.unread.Set(problemOf("The conversation could not be read", err))
}
