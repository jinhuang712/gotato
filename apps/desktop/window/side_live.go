package window

import (
	"path/filepath"
	"slices"
	"time"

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
	steps outOf
	step  string
	text  string
}

// A cut follow can leave an earlier Run on screen. Only a current history
// can supply the sidebar with a start time, progress or readings.
func (cv *conversation) cardReady() bool {
	return cv != nil && cv.read.Get() && cv.unread.Get() == "" && !cv.down.Get()
}

// live is what the window knows of the Run of a Session the list says is
// running. A binding that calls it follows the conversation's Events.
func (c *conversations) live(s contract.SessionInfo) liveFacts {
	c.followed.Get()
	cv := c.byID[s.ID]
	if !cv.cardReady() {
		return liveFacts{}
	}
	return liveOf(cv.state(), s.UpdatedAt)
}

// withEvents is a Session as the list says it, with what the Events of its
// conversation say of a Run the list does not know yet, when the window
// follows them and that follow did not end with an error. A binding that calls
// it follows the conversation's Events.
func (c *conversations) withEvents(s contract.SessionInfo) contract.SessionInfo {
	c.followed.Get()
	cv := c.byID[s.ID]
	if !cv.cardReady() {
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
	items, activity := st.Items(), st.Run().Activity
	switch activity {
	case timeline.ActivityRunningTool:
		if at := lastFunc(items, toolRuns); at >= 0 {
			if delegates(items[at]) {
				return agentsWork(agentsWaitedFor(items))
			}
			return toolNow(items[at].Tool)
		}
	case timeline.ActivityStreamingReply:
		if at := len(items) - 1; at >= 0 && items[at].Kind == timeline.ItemThinking && items[at].Streaming {
			return thoughtLabel(items[at])
		}
	}
	return workWord(activity)
}

// agentsWaitedFor is how many calls of sub-agents run.
func agentsWaitedFor(items []*timeline.Item) int {
	n := 0
	for _, it := range items {
		if toolRuns(it) && delegates(it) {
			n++
		}
	}
	return n
}

// agentsWork says that n sub-agents work.
func agentsWork(n int) string {
	if n == 1 {
		return "1 sub-agent works"
	}
	return plural(n, "sub-agent") + " work"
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
	c.followed.Get()
	var starts []time.Time
	for _, s := range c.sessions.Get() {
		cv := c.byID[s.ID]
		if !cv.cardReady() || s.Pause == contract.PausePaused {
			continue
		}
		run := cv.state().Run()
		if run.Running && !run.StartedAt.IsZero() {
			starts = append(starts, run.StartedAt)
		}
	}
	return starts
}

// anyRunning reports whether any conversation is at work, whatever the window shows.
// A binding that calls it follows the list.
func (a *App) anyRunning() bool {
	return a.link.Get() == linkUp && slices.ContainsFunc(a.convs.sessions.Get(), atWork)
}
