package window

import (
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// liveFacts is what the card of a running conversation says of its Run. The
// zero liveFacts is a Run the window knows nothing of.
type liveFacts struct {
	// since is when the Run started, and doing what it does now.
	since time.Time
	doing string
	// steps is how far the Agent's plan is, and step the name of the one a card
	// names. text is the last text of the Run that is written to its end.
	steps stepCount
	step  string
	text  string
}

// live is what the window knows of the Run of a Session the list says is
// running. A binding that calls it follows the conversation's Events.
func (c *conversations) live(s contract.SessionInfo) liveFacts {
	c.followed.Get()
	cv := c.byID[s.ID]
	if cv == nil {
		return liveFacts{}
	}
	return liveOf(cv.state(), s.UpdatedAt)
}

// withEvents is a Session as the list says it, with what the Events of its
// conversation say of a Run the list does not know yet, when the window
// follows them. A binding that calls it follows the conversation's Events.
func (c *conversations) withEvents(s contract.SessionInfo) contract.SessionInfo {
	c.followed.Get()
	cv := c.byID[s.ID]
	if cv == nil {
		return s
	}
	return eventsAhead(s, cv.state())
}

// eventsAhead is a Session as the list says it, with what its Events say of
// a Run the list does not know yet. The list and the Events come apart, and
// the Events reach the window first, so a card says of a Run what the
// conversation beside it shows: that a Run started, and that one completed
// with what the model wrote last. Why a Run failed is the list's alone to
// say, so a Run that ended another way waits for the list.
func eventsAhead(s contract.SessionInfo, st *timeline.State) contract.SessionInfo {
	run := st.Run()
	var listedEnd time.Time
	if s.Last != nil {
		listedEnd = s.Last.EndedAt
	}
	switch {
	case run.ID == "":
	case run.Running:
		if !s.Running && run.StartedAt.After(listedEnd) {
			s.Running = true
		}
	case run.Status != core.RunStatusCompleted || !run.EndedAt.After(listedEnd):
	case !s.Running || run.EndedAt.After(s.UpdatedAt):
		s.Running, s.UpdatedAt = false, run.EndedAt
		s.Last = &contract.LastRun{Status: string(run.Status), StartedAt: run.StartedAt, EndedAt: run.EndedAt, Reply: lastSaid(st.Items())}
	}
	return s
}

// liveOf reads the facts of a Run the list said was running at the time
// listed. The list and the Events come apart: a Run that ended another way
// than completed keeps its facts until the list says so, and one whose start
// is yet to come only works.
func liveOf(st *timeline.State, listed time.Time) liveFacts {
	run := st.Run()
	switch {
	case run.ID == "":
		return liveFacts{}
	case !run.Running && !run.EndedAt.After(listed):
		return liveFacts{doing: wordWorking}
	}
	now := planOf(st.Semantic(), run)
	return liveFacts{since: run.StartedAt, doing: doingNow(st), steps: now.count(), step: now.inCard().Label, text: lastSaid(st.Items())}
}

// doingNow says what a Run does in a few words: the tool call that runs, that
// the model thinks, or that it works.
func doingNow(st *timeline.State) string {
	items := st.Items()
	switch st.Run().Activity {
	case timeline.ActivityCompacting:
		return wordCompacting
	case timeline.ActivityRunningTool:
		if at := lastFunc(items, toolRuns); at >= 0 {
			return toolNow(items[at].Tool)
		}
	case timeline.ActivityStreamingReply:
		if at := len(items) - 1; at >= 0 && items[at].Kind == timeline.ItemThinking && items[at].Streaming {
			return thoughtLabel(items[at])
		}
	}
	return wordWorking
}

// toolRuns reports whether an item is a tool call that runs.
func toolRuns(it *timeline.Item) bool {
	return it.Kind == timeline.ItemTool && it.Tool.State == timeline.ToolRunning
}

// toolNow is a tool call in a few words: its verb and what it is done to, a
// file by its name alone.
func toolNow(t *timeline.ToolCall) string {
	to := t.Summary
	if to == "" {
		return toolVerb(t)
	}
	switch t.ToolID {
	case contract.ToolRead, contract.ToolWrite, contract.ToolEdit, contract.ToolView:
		to = filepath.Base(to)
	}
	return toolVerb(t) + " " + to
}

// lastSaid is the last text of the last Run that is written to its end, as a
// card writes it.
func lastSaid(items []*timeline.Item) string {
	at := lastFunc(items, func(it *timeline.Item) bool {
		return it.StartsRun || isText(it) && !it.Streaming && it.Text != ""
	})
	if at < 0 || !isText(items[at]) {
		return ""
	}
	return oneLine(items[at].Text)
}

// runStarts is when each Run in flight started, as far as the window knows. A
// binding that calls it follows the list, and the Events of what runs.
func (c *conversations) runStarts() []time.Time {
	var starts []time.Time
	for _, s := range c.sessions.Get() {
		if !s.Running {
			continue
		}
		if at := c.live(s).since; !at.IsZero() {
			starts = append(starts, at)
		}
	}
	return starts
}

// anyRunning reads the full list, independent of the window's selection and filters.
func (a *App) anyRunning() bool {
	return a.link.Get() == linkUp && slices.ContainsFunc(a.convs.sessions.Get(), func(s contract.SessionInfo) bool { return s.Running })
}

// followRunning follows every conversation the list says is running, also one
// the person never opened, and lets each go once it neither shows nor runs.
func (a *App) followRunning() {
	if show := a.cfg.SetRunning; show != nil {
		ui.Watch(a.anyRunning, func(running, _ bool) { show(running) })
	}
	ui.WatchFunc(a.convs.sessions.Get, func(list, _ []contract.SessionInfo) {
		for _, s := range list {
			if s.Running {
				a.convs.followNow(s.ID)
			}
		}
		for id := range a.convs.byID {
			a.convs.letGo(id)
		}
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
		c.byID[id] = cv
		c.followed.Update(func(n int) int { return n + 1 })
	}
	if cv.feed == nil {
		c.follow(cv, backend)
	}
}

// letGo ends the follow of a conversation that neither shows nor runs, by its
// Events and by the list, and drops its history, which the Daemon keeps. What
// the person did to its view stays, so it comes back as it was left.
func (c *conversations) letGo(id string) {
	cv := c.byID[id]
	if cv == nil || cv.feed == nil || !cv.read.Peek() || c.selected.Peek() == id || cv.live.Peek().Run().Running || ui.Untrack(func() bool { return c.listedRunning(id) }) {
		return
	}
	cv.release()
}

// listedRunning reports whether the list says a conversation is running.
func (c *conversations) listedRunning(id string) bool {
	s, _ := c.session(id)
	return s.Running
}

// release ends the follow of a conversation and drops its history.
func (cv *conversation) release() {
	cv.stop()
	cv.feed, cv.list, cv.theme, cv.stands.list = nil, nil, nil, nil
	cv.live.Set(cv.freshTimeline())
}

// unfollowed takes the error that ended the follow of a conversation. The open
// one says it. Any other is let go without a word, and is followed again as it
// opens, or as the list changes while it runs.
func (c *conversations) unfollowed(cv *conversation, err error) {
	if c.selected.Peek() != cv.id {
		cv.release()
		cv.down.Set(false)
		return
	}
	cv.down.Set(true)
	cv.problem.Set(problemOf("The conversation could not be read", err))
}
