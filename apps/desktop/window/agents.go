package window

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// This file is what the window knows of the sub-agents of a conversation. Each is a
// Session of its own, which the list of conversations leaves out. The Daemon lists
// those of one conversation, and the window follows the Events of those that work,
// so a card says what its sub-agent does as the sub-agent does it.

// agentState is what a sub-agent does, or how it ended.
type agentState int

const (
	agentWorking agentState = iota
	// agentWaiting is one that goes on by itself, once it has an answer or the
	// provider takes its request.
	agentWaiting
	// agentPaused is one that does nothing until it is resumed.
	agentPaused
	agentDone
	agentFailed
	// agentStopped is one that was stopped and does not go on.
	agentStopped
	agentStates
)

// agentSigns gives each state its word, mark and color. The mark of one that works
// moves.
var agentSigns = [agentStates]sign{
	agentWorking: {name: wordWorking, ink: colors.running},
	agentWaiting: {name: "Waiting", mark: iconClock, ink: colors.warn},
	agentPaused:  {name: "Paused", mark: iconSidePaused, ink: colors.text},
	agentDone:    {name: "Done", mark: iconDone, ink: colors.ok},
	agentFailed:  {name: "Failed", mark: iconAlert, ink: colors.bad},
	agentStopped: {name: "Stopped", mark: iconHalted, ink: colors.muted},
}

// goes reports whether a sub-agent in the state is at work.
func (s agentState) goes() bool { return s <= agentPaused }

// agentFacts is what the card of a sub-agent says. It holds only values that can be
// compared, so that a card is drawn again only as what it says changes.
type agentFacts struct {
	// id is its Session, and "" until the Daemon says it.
	id    string
	state agentState
	// said is what it does, how it ended, or the message between it and somebody
	// else that came last, which told says.
	said string
	told bool
	// locked says that it takes no messages.
	locked bool
	// since is when it began, less the time that it did nothing between two Runs,
	// and zero when that is not known. took is how long one that ended worked.
	since time.Time
	took  time.Duration
}

// helpersOf returns the sub-agents of a conversation as the Daemon last listed them.
func helpersOf(d *daemon, cv *conversation) *mirror[[]contract.Helper] {
	if cv.helpers == nil {
		// [LIMITATION] a list that could not be read stays as it was, and is asked for again at the next change.
		cv.helpers = newMirror(d, always(func(daemon Backend, ctx context.Context) ([]contract.Helper, error) {
			return daemon.Helpers(ctx, cv.id)
		}), func(error) {})
	}
	return cv.helpers
}

// agent finds a sub-agent by its Session, and the conversation that started it. A
// binding that calls it follows the lists.
func (c *conversations) agent(id string) (h contract.Helper, of *conversation, ok bool) {
	c.followed.Get()
	if id == "" {
		return contract.Helper{}, nil, false
	}
	for _, cv := range c.byID {
		if cv.helpers == nil {
			continue
		}
		for _, h := range cv.helpers.Get() {
			if h.ID == id {
				return h, cv, true
			}
		}
	}
	return contract.Helper{}, nil, false
}

// isAgent reports whether the window knows a Session as a sub-agent, for a handler.
func (c *conversations) isAgent(id string) bool {
	return ui.Untrack(func() bool { _, _, ok := c.agent(id); return ok })
}

// adopt makes a conversation one of c, which knows its sub-agents.
func (c *conversations) adopt(cv *conversation) {
	cv.convs = c
	helpersOf(c.daemon, cv)
}

// followAgents keeps the sub-agents of the conversation that shows up to date, and
// those of the ones over it that the person goes back to. It asks for them as
// agentNews says, and follows the Events of those that work.
func (a *App) followAgents() {
	ui.WatchFunc(a.convs.agentNews, func(now, was []agentNews) {
		for _, n := range now {
			if n.calls > 0 && !slices.Contains(was, n) {
				n.of.helpers.reload()
			}
		}
	}, slices.Equal[[]agentNews])
	ui.WatchFunc(a.convs.agentsAtWork, func(ids, _ []string) {
		for _, id := range ids {
			a.convs.followNow(id)
		}
	}, nil)
}

// agentNews is what may change the list of the sub-agents of a conversation: a word
// of the Daemon about its Sessions, and a spawn call that starts or ends.
type agentNews struct {
	of           *conversation
	calls, words int
}

func (c *conversations) agentNews() []agentNews {
	words := c.sessions.words.Get()
	var news []agentNews
	for _, cv := range c.hosts() {
		news = append(news, agentNews{cv, spawnMoves(cv.state().Items()), words})
	}
	return news
}

// agentsAtWork are the Sessions of the sub-agents that work.
func (c *conversations) agentsAtWork() []string {
	var ids []string
	for _, cv := range c.hosts() {
		for _, h := range cv.helpers.Get() {
			if h.Running {
				ids = append(ids, h.ID)
			}
		}
	}
	return ids
}

// spawnMoves counts the starts and the ends of the spawn calls among items.
func spawnMoves(items []*timeline.Item) int {
	n := 0
	for _, it := range items {
		if !delegates(it) {
			continue
		}
		if n++; !callGoes(it.Tool) {
			n++
		}
	}
	return n
}

// callGoes reports whether a tool call has not ended.
func callGoes(t *timeline.ToolCall) bool {
	return t.State == timeline.ToolPending || t.State == timeline.ToolRunning
}

// delegates reports whether an item is a call that starts a sub-agent.
func delegates(it *timeline.Item) bool { return it.Kind == timeline.ItemTool && startsAgent(it.Tool) }

// startsAgent reports whether a tool call is to start a sub-agent now.
func startsAgent(t *timeline.ToolCall) bool { return t.ToolID == contract.ToolSpawn && !scheduled(t) }

// scheduled reports whether a spawn call only plans a sub-agent for later.
func scheduled(t *timeline.ToolCall) bool {
	if t.Metadata[contract.MetaScheduleID] != "" {
		return true
	}
	args := spawnArgs(t)
	return cmp.Or(args.After, args.Every, args.Cron) != ""
}

// spawnArgs are the arguments of a spawn call, and none for one that is not whole.
func spawnArgs(t *timeline.ToolCall) contract.SpawnArgs {
	var args contract.SpawnArgs
	if json.Unmarshal(t.Args, &args) != nil {
		return contract.SpawnArgs{}
	}
	return args
}

// helperOf finds the sub-agent of a spawn call, as the Daemon and its Events say it.
func (cv *conversation) helperOf(t *timeline.ToolCall) (contract.Helper, bool) {
	h, ok := cv.listedOf(t)
	if !ok {
		return h, false
	}
	return cv.convs.agentNow(h), true
}

// listedOf finds the sub-agent of a spawn call in the list of the Daemon, which
// alone knows its Session while the call runs.
func (cv *conversation) listedOf(t *timeline.ToolCall) (contract.Helper, bool) {
	if cv.helpers == nil {
		return contract.Helper{}, false
	}
	id := t.Metadata[contract.MetaSessionID]
	for _, h := range slices.Backward(cv.helpers.Get()) {
		if id != "" && h.ID == id || id == "" && cv.startedBy(t, h) {
			return h, true
		}
	}
	return contract.Helper{}, false
}

// startedBy reports whether a spawn call of the conversation started a sub-agent.
func (cv *conversation) startedBy(t *timeline.ToolCall, h contract.Helper) bool {
	// [CONTRACT] a provider may reuse a CallID, so one that began before the call is of another.
	return h.Parent == cv.id && h.SpawnCall == string(t.CallID) && !h.CreatedAt.Before(t.Started)
}

// agentNow is a sub-agent as the list has it, with what its Events say of a Run
// that the list does not know yet.
func (c *conversations) agentNow(h contract.Helper) contract.Helper {
	if c == nil {
		return h
	}
	was := h.Last
	h.SessionInfo = c.withEvents(h.SessionInfo)
	if last := h.Last; last != nil && (was == nil || last.EndedAt.After(was.EndedAt)) {
		h.WorkedMS += last.EndedAt.Sub(last.StartedAt).Milliseconds()
	}
	return h
}

// keepAgentEnd has the list say what the Events of a sub-agent said, as the window
// lets go of them. The list may be older, and say that it still works.
func (c *conversations) keepAgentEnd(cv *conversation) {
	var h, now contract.Helper
	var of *conversation
	ui.Untrack(func() bool {
		h, of, _ = c.agent(cv.id)
		now = c.agentNow(h)
		return true
	})
	if of == nil || now.Running == h.Running && now.WorkedMS == h.WorkedMS {
		return
	}
	of.helpers.learn(func(list []contract.Helper) []contract.Helper {
		list = append([]contract.Helper(nil), list...)
		for i := range list {
			if list[i].ID == now.ID {
				list[i] = now
			}
		}
		return list
	})
}

// spawned gives the sub-agent of a tool call to the rows of the conversation, and
// false for a call that started none: another tool, a plan for later, or a spawn
// that was refused. A detached one is a conversation of its own, which nothing here
// waits for.
func (cv *conversation) spawned(t *timeline.ToolCall) (delegation, bool) {
	if !startsAgent(t) {
		return delegation{}, false
	}
	h, listed := cv.helperOf(t)
	d := delegation{id: cmp.Or(t.Metadata[contract.MetaSessionID], h.ID)}
	if d.id == "" && !callGoes(t) {
		return delegation{}, false
	}
	switch mode := cmp.Or(h.SpawnMode, t.Metadata[contract.MetaSpawnMode]); {
	case callGoes(t):
		d.runs = true
	case mode == contract.SpawnModeDetach:
	default:
		d.runs = h.Running && !cv.convs.calledByPerson(d.id)
		d.owes = mode == contract.SpawnModeNotify && (h.Running || cv.reportsDue() > 0 && (!listed || h.Last != nil))
	}
	return d, true
}

// calledByPerson reports whether a person started the Run that a sub-agent is in, by
// a message to one that was done. The conversation that started it is done with it.
func (c *conversations) calledByPerson(id string) bool {
	cv := c.byID[id]
	if !cv.cardReady() {
		return false
	}
	items := cv.state().Items()
	at := lastFunc(items, func(it *timeline.Item) bool { return it.Kind == timeline.ItemUser && it.StartsRun })
	return at >= 0 && items[at].From == nil
}

// reportsDue is how many reports of its sub-agents are on their way to the
// conversation. A binding that calls it follows the list.
func (cv *conversation) reportsDue() int {
	if cv.convs == nil {
		return 0
	}
	info, _ := cv.convs.session(cv.id)
	return info.Helpers
}

// agentName is what the card of a spawn call calls its sub-agent: the title that the
// Agent gave it, or the start of its task. An Agent that wrote a recap instead, which
// every tool takes, named it by that.
func agentName(t *timeline.ToolCall) string { return cmp.Or(toolRecap(t), t.Summary, "Sub-agent") }

// agentFacts is what the card of a spawn call says. A binding that calls it follows
// the conversation, the list of its sub-agents and the Events of this one.
func (cv *conversation) agentFacts(it *timeline.Item) agentFacts {
	cv.state()
	t := it.Tool
	if t.Metadata[contract.MetaSpawnMode] == contract.SpawnModeDetach && cv.convs != nil {
		info, _ := cv.convs.session(t.Metadata[contract.MetaSessionID])
		return cv.convs.factsOf(contract.Helper{SessionInfo: cv.convs.withEvents(info)}, cv.id)
	}
	h, listed := cv.helperOf(t)
	if listed && (h.Running || h.Last != nil) {
		return cv.convs.factsOf(h, cv.id)
	}
	f := agentFacts{id: cmp.Or(h.ID, t.Metadata[contract.MetaSessionID]), locked: h.Locked || spawnArgs(t).Locked}
	switch {
	case callGoes(t):
		f.since = t.Started
	case t.State == timeline.ToolCanceled:
		f.state = agentStopped
	case t.State != timeline.ToolOK:
		f.state, f.said, f.took = agentFailed, oneLine(it.Text), t.Elapsed
	case t.Metadata[contract.MetaSpawnMode] == contract.SpawnModeNotify && !listed && !cv.run().Running && cv.reportsDue() == 0:
		// The Daemon has it no more.
		f.state = agentStopped
	case t.Metadata[contract.MetaSpawnMode] != contract.SpawnModeNotify:
		f.state, f.said, f.took = agentDone, oneLine(spawnReply(it.Text)), t.Elapsed
	}
	return f
}

// spawnReply is what a sub-agent answered, without the line over it that tells the
// model its Session.
func spawnReply(result string) string {
	if head, reply, ok := strings.Cut(result, "\n"); ok && strings.HasPrefix(head, "[spawn session=") {
		return reply
	}
	return result
}

// factsOf is what a card says of a sub-agent the Daemon knows, which the
// conversation by started.
func (c *conversations) factsOf(h contract.Helper, by string) agentFacts {
	worked := time.Duration(h.WorkedMS) * time.Millisecond
	f := agentFacts{id: h.ID, took: worked, locked: h.Locked}
	if !h.Running {
		f.state, f.said = agentEnd(h.Last)
		return f
	}
	if cv := c.byID[h.ID]; cv.cardReady() {
		run := cv.run()
		now := agentAct(cv.state().Items(), by)
		f.said, f.told = now.said, now.told
		if now.waits {
			f.state = agentWaiting
		}
		if run.Activity == timeline.ActivityWaitingProvider {
			f.state, f.said, f.told = agentWaiting, "for the provider", false
		}
		if !run.StartedAt.IsZero() {
			f.since = run.StartedAt.Add(-worked)
		}
	}
	if h.Pause == contract.PausePaused {
		// How long it stood still is not known, so no time counts.
		f.state, f.since = agentPaused, time.Time{}
	}
	return f
}

// agentEnd is how a sub-agent ended, with the start of its result or the reason.
func agentEnd(last *contract.LastRun) (agentState, string) {
	if last == nil {
		return agentWorking, ""
	}
	switch core.RunStatus(last.Status) {
	case core.RunStatusCompleted:
		return agentDone, oneLine(last.Reply)
	case core.RunStatusCanceled:
		return agentStopped, ""
	}
	return agentFailed, failureText(*last)
}

// agentAct is the last thing that happened to a sub-agent, which the conversation by
// started: the tool call it made, or a message to it or from it.
func agentAct(items []*timeline.Item, by string) act {
	for _, it := range slices.Backward(items) {
		if it.Kind == timeline.ItemUser {
			return toldAct(it)
		}
		if it.Kind != timeline.ItemTool {
			continue
		}
		if it.Tool.ToolID != contract.ToolSend {
			return act{said: cmp.Or(toolRecap(it.Tool), toolNow(it.Tool))}
		}
		// What it sends to another Session is no news here.
		if sent, ok := sentAct(it.Tool, by); ok {
			return sent
		}
	}
	return act{}
}

// act is what a sub-agent does, in a few words.
type act struct {
	said string
	// told says that it is a message, and waits that the sub-agent waits for the
	// answer to it.
	told, waits bool
}

// toldAct is a message to a sub-agent. Its task says nothing: its name does.
func toldAct(it *timeline.Item) act {
	switch {
	case it.From == nil:
		return act{said: "You: " + oneLine(it.Text), told: true}
	case it.From.Kind == contract.SenderAgent:
		return act{said: "Told: " + oneLine(it.Text), told: true}
	}
	return act{}
}

// sentAct is a message of a sub-agent to the conversation to, and false for one to
// another Session.
func sentAct(t *timeline.ToolCall, to string) (act, bool) {
	var args contract.SendArgs
	if err := json.Unmarshal(t.Args, &args); err != nil || args.To != to {
		return act{}, false
	}
	if args.Mode == contract.SendModeWait || args.Expect == contract.SendExpectMustRespond {
		return act{said: "Asks: " + oneLine(args.Message), told: true, waits: args.Mode == contract.SendModeWait && callGoes(t)}, true
	}
	return act{said: "Says: " + oneLine(args.Message), told: true}, true
}
