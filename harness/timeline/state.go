package timeline

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// State is what a Client shows of one Session, folded from its Events. It is
// not safe for use by several goroutines at once.
type State struct {
	head  uint64
	items []*Item
	ids   map[string]bool
	past  branches

	replies map[models.MessageID]*reply
	open    *reply

	tools map[models.ToolCallID]*Item
	// reports holds the arguments of the update_session calls that have no
	// result yet.
	reports map[models.ToolCallID][]byte
	running map[models.ToolCallID]bool
	// unended holds the calls that have neither ended nor got a result.
	unended map[models.ToolCallID]bool

	run Run
	// fresh says the Run in flight has committed no message yet.
	fresh        bool
	compacting   bool
	compactionAt time.Time
	semantic     Semantic
	plans        plans

	queue   []Queued
	dropped []Queued
	notes   map[models.MessageID]string

	ledger  Ledger
	changed map[string]int
	seen    map[string]bool

	context Context
	usage   models.Usage

	// requests are the model requests so far, and turns how many of them are
	// Turns.
	requests []TurnUsage
	turns    int
	clock    turnClock
	// nextOrigin collects the inputs committed for the next Turn.
	nextOrigin RequestOrigin
	// compacted says a compaction ended with no Turn in flight, so the next
	// Turn follows it.
	compacted bool

	// closed is the last Segment closed, until its compaction ends.
	closed core.Segment

	// given is what the model was last given beside the conversation.
	given given
	// asked is the person's last message. shown says the model made an Item
	// since, and repliedBefore that it made one before that message.
	asked                *Item
	shown, repliedBefore bool
}

// New returns an empty State.
func New() *State {
	return &State{
		ids:     map[string]bool{},
		past:    branches{made: map[*Item]uint64{}, parent: map[*Item]*Item{}, sent: map[*Item][]*Item{}},
		replies: map[models.MessageID]*reply{},
		tools:   map[models.ToolCallID]*Item{},
		reports: map[models.ToolCallID][]byte{},
		running: map[models.ToolCallID]bool{},
		unended: map[models.ToolCallID]bool{},
		notes:   map[models.MessageID]string{},
		changed: map[string]int{},
		seen:    map[string]bool{},
		run:     Run{Activity: ActivityIdle},
		clock:   turnClock{open: -1},
	}
}

// Apply folds one Event in. A stored Event whose Number is not above Head is
// ignored, so a replay is harmless. It reports whether anything a view shows
// changed.
func (s *State) Apply(e core.Event) bool {
	h := e.Head()
	if e.Class() == core.EventClassStored && h.Number != 0 {
		// [CONTRACT] a stored Event replayed on reattach is folded in once.
		if h.Number <= s.head {
			return false
		}
		s.head = h.Number
	}
	before := s.run.Activity
	turned := s.applyTurns(e)
	changed := s.applyConversation(e) || s.applySession(e)
	s.run.Activity = s.activity()
	return turned || changed || s.run.Activity != before
}

// applyConversation folds the Events of replies and tool calls.
func (s *State) applyConversation(e core.Event) bool {
	switch e := e.(type) {
	case core.ReplyStarted:
		return s.replyStarted(e)
	case core.ReasoningDelta:
		return s.reasoningDelta(e)
	case core.TextDelta:
		return s.textDelta(e)
	case core.ToolCallOpened:
		return s.toolCallOpened(e)
	case core.ReplyPartKept:
		return s.replyPartKept(e)
	case core.ReplyEnded:
		return s.finishReply(e.Message, e.Model, false, e.Time)
	case core.ReplyCutOff:
		return s.finishReply(e.Message, "", true, e.Time)
	case core.ToolStarted:
		return s.toolStarted(e)
	case core.ToolProgress:
		return s.toolProgress(e)
	case core.ToolEnded:
		return s.toolEnded(e)
	case core.ToolResultCommitted:
		return s.toolResultCommitted(e)
	case core.ToolResultSpilled:
		return s.toolResultSpilled(e)
	}
	return false
}

// applySession folds the Events of Runs, messages, notices and compactions.
func (s *State) applySession(e core.Event) bool {
	switch e := e.(type) {
	case core.RunStarted:
		return s.runStarted(e)
	case core.RunEnded:
		return s.runEnded(e)
	case core.TurnStarted:
		s.run.Turns++
		return true
	case core.TurnEnded:
		s.closeOpen(e.Time)
		s.context.Usage = e.Usage
		return true
	case core.ContextBuilt:
		return s.contextBuilt(e)
	case core.MessageQueued:
		return s.messageQueued(e)
	case core.MessageCommitted:
		return s.messageCommitted(e)
	case core.MessageDropped:
		return s.messageDropped(e.MessageID, e.Source, e.Why, e.Time)
	case core.MessageRejected:
		return s.messageDropped(e.MessageID, e.Source, e.Why, e.Time)
	case core.NoticeCommitted:
		return s.noticeCommitted(e)
	case core.SessionCreated:
		s.context.Compactions += len(e.Compactions)
		return len(e.Compactions) > 0
	case core.CompactionStarted:
		s.closeOpen(e.Time)
		s.compacting = true
		s.compactionAt = e.Time
		return true
	case core.CompactionFailed:
		s.compacting = false
		s.compactionAt = time.Time{}
		return true
	case core.SegmentClosed:
		s.segmentClosed(e.Segment)
		return false
	case core.CompactionEnded:
		return s.compactionEnded(e)
	case core.SessionRewound:
		return s.sessionRewound(e)
	}
	return false
}

// Head returns the Number of the last stored Event applied.
func (s *State) Head() uint64 { return s.head }

// Items returns the conversation as it stands, in order: what a Session that
// went back left behind is not in it. The slice is the State's own.
func (s *State) Items() []*Item { return s.items }

// Run returns the Run in flight, or the last one.
func (s *State) Run() Run { return s.run }

// Semantic returns what the Agent reported.
func (s *State) Semantic() Semantic {
	m := s.semantic
	m.Steps = slices.Clone(m.Steps)
	return m
}

// Usage returns the sum of the usage of the Runs that ended.
func (s *State) Usage() models.Usage { return s.usage }

// Context returns what the last request held.
func (s *State) Context() Context { return s.context }

// Ledger returns the files read and changed, the tasks started, the skills
// loaded, the sources read and the MCP servers used.
func (s *State) Ledger() Ledger {
	return Ledger{
		Changed:     slices.Clone(s.ledger.Changed),
		ChangedMore: s.ledger.ChangedMore,
		Read:        slices.Clone(s.ledger.Read),
		Tasks:       slices.Clone(s.ledger.Tasks),
		Skills:      slices.Clone(s.ledger.Skills),
		Sources:     slices.Clone(s.ledger.Sources),
		MCPServers:  slices.Clone(s.ledger.MCPServers),
	}
}

// activity says what the Run does now.
func (s *State) activity() Activity {
	switch {
	case !s.run.Running:
		return ActivityIdle
	case s.compacting:
		return ActivityCompacting
	case s.waitingSubagents():
		return ActivityWaitingSubagents
	case len(s.running) > 0:
		return ActivityRunningTool
	case s.open != nil && s.open.streaming:
		return ActivityStreamingReply
	}
	return ActivityWaitingModel
}

func (s *State) waitingSubagents() bool {
	for id := range s.running {
		if item := s.tools[id]; item != nil && item.Tool != nil && item.Tool.ToolID == contract.ToolSpawn {
			return true
		}
	}
	return false
}

func (s *State) runStarted(e core.RunStarted) bool {
	s.run = Run{ID: e.RunID, Running: true, StartedAt: e.Time, Status: core.RunStatusRunning}
	s.fresh = true
	return true
}

func (s *State) runEnded(e core.RunEnded) bool {
	s.closeOpen(e.Time)
	clear(s.running)
	s.endOpen(e.Status, e.Cause)
	s.compacting = false
	s.run.ID = e.RunID
	s.run.Running = false
	s.run.EndedAt = e.Time
	s.run.Status = e.Status
	s.run.Turns = int(e.Turns)
	s.run.ToolCalls = int(e.ToolCalls)
	s.usage = addUsage(s.usage, e.Usage)
	if e.Status != core.RunStatusCompleted {
		s.add(&Item{Kind: ItemRunEnd, At: e.Time, Status: e.Status, Cause: e.Cause, Error: e.Error},
			"run_end:"+keyOf(string(e.RunID), e.Number))
	}
	return true
}

func (s *State) contextBuilt(e core.ContextBuilt) bool {
	// A request rebuilt after compaction or an overflow replaces the old one.
	if t := s.openTurn(); t != nil {
		t.Request = requestOf(e.Parts)
	}
	s.context.recordRequest(e)
	return true
}

func (c *Context) recordRequest(e core.ContextBuilt) {
	c.PrefixStable = c.PrefixHash != "" && c.PrefixHash == e.PrefixHash
	c.PrefixHash = e.PrefixHash
	c.SystemTokens, c.ToolDefsTokens, c.SegmentsTokens, c.HistoryTokens, c.ToolResultsTokens, c.NoticeTokens = 0, 0, 0, 0, 0, 0
	for _, part := range e.Parts {
		switch part.Kind {
		case core.ContextPartKindInstruction:
			c.SystemTokens += part.Tokens
		case core.ContextPartKindTools:
			c.ToolDefsTokens += part.Tokens
		case core.ContextPartKindSegment:
			c.SegmentsTokens += part.Tokens
		case core.ContextPartKindToolResult:
			c.ToolResultsTokens += part.Tokens
		case core.ContextPartKindNotice:
			c.NoticeTokens += part.Tokens
		default:
			c.HistoryTokens += part.Tokens
		}
	}
	c.TotalTokens = c.SystemTokens + c.ToolDefsTokens + c.SegmentsTokens + c.HistoryTokens + c.ToolResultsTokens + c.NoticeTokens
}

func (s *State) compactionEnded(e core.CompactionEnded) bool {
	s.compacting = false
	startedAt := s.compactionAt
	s.compactionAt = time.Time{}
	// History lists every compaction so far; a Checkpoint without it adds one.
	s.context.Compactions = max(s.context.Compactions+1, len(e.History))
	s.compactionSeen()
	item := &Item{Kind: ItemCompaction, At: e.Time, Compaction: e.Compaction, Elapsed: compactionElapsed(e.Compaction, startedAt, e.Time)}
	if e.Compaction != nil {
		s.recapUsed(recapRecordOf(e))
		if e.Compaction.Segment == s.closed.Number {
			item.Text = strings.TrimSpace(s.closed.Recap)
		}
	}
	s.closed = core.Segment{}
	s.add(item, "compaction:"+keyOf("", e.Number))
	return true
}

func compactionElapsed(c *core.Compaction, startedAt, endedAt time.Time) time.Duration {
	if c != nil && c.ElapsedMS > 0 {
		return elapsedMS(c.ElapsedMS)
	}
	if !startedAt.IsZero() && endedAt.After(startedAt) {
		return endedAt.Sub(startedAt)
	}
	return 0
}

func recapRecordOf(e core.CompactionEnded) recapRecord {
	return recapRecord{
		run: e.Running, at: e.Time, usage: e.Compaction.RecapUsage, segment: e.Compaction.Segment,
		elapsed: elapsedMS(e.Compaction.ElapsedMS), replyElapsed: elapsedMS(e.Compaction.RecapElapsedMS),
	}
}

func (s *State) noticeCommitted(e core.NoticeCommitted) bool {
	kind, text := "", models.TextOf(e.Message)
	if e.Message.Notice != nil {
		kind = e.Message.Notice.Kind
	}
	if kind != contract.NoticeToolsOffered && !s.ruleNotice(kind, text) {
		s.add(&Item{Kind: ItemNotice, At: e.Time, Text: text, NoticeKind: kind}, "notice:"+keyOf(string(e.Message.ID), e.Number))
	}
	return true
}

// add appends item to the conversation under an ID made from base.
func (s *State) add(item *Item, base string) *Item {
	return s.insertBefore(item, base, nil)
}

// insertBefore puts item right before next in the conversation, or at the end
// when next is not in it.
func (s *State) insertBefore(item *Item, base string, next *Item) *Item {
	item.ID = s.newID(base)
	s.items = insertItem(s.items, item, next)
	s.past.items = insertItem(s.past.items, item, next)
	s.past.made[item] = s.head
	return item
}

// insertItem puts item right before next in items, or at their end.
func insertItem(items []*Item, item, next *Item) []*Item {
	i := -1
	if next != nil {
		i = slices.Index(items, next)
	}
	if i < 0 {
		return append(items, item)
	}
	return slices.Insert(items, i, item)
}

// newID returns base, or base with a counter when base is taken, so IDs stay
// unique and come out the same on every replay.
func (s *State) newID(base string) string {
	id := base
	for n := 2; s.ids[id]; n++ {
		id = base + "#" + strconv.Itoa(n)
	}
	s.ids[id] = true
	return id
}

// keyOf returns id, or the Event's number when id is empty.
func keyOf(id string, number uint64) string {
	if id != "" {
		return id
	}
	return "n" + strconv.FormatUint(number, 10)
}

func addUsage(total, u models.Usage) models.Usage {
	total.InputTokens += u.InputTokens
	total.OutputTokens += u.OutputTokens
	total.TotalTokens += u.TotalTokens
	total.CacheReadTokens += u.CacheReadTokens
	total.CacheWriteTokens += u.CacheWriteTokens
	return total
}

// elapsedMS turns milliseconds into a Duration.
func elapsedMS(ms float64) time.Duration { return time.Duration(ms * float64(time.Millisecond)) }
