package timeline

import (
	"slices"
	"strconv"
	"time"

	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/models"
)

// State is what a Client shows of one Session, folded from its Events. It is
// not safe for use by several goroutines at once.
type State struct {
	head  uint64
	items []*Item
	ids   map[string]bool

	replies map[models.MessageID]*reply
	open    *reply

	tools    map[models.ToolCallID]*Item
	protocol map[models.ToolCallID]bool
	running  map[models.ToolCallID]bool
	// unended holds the calls that have neither ended nor got a result.
	unended map[models.ToolCallID]bool

	run        Run
	compacting bool
	semantic   Semantic

	queue   []Queued
	dropped []Queued
	notes   map[models.MessageID]string

	ledger  Ledger
	changed map[string]int
	seen    map[string]bool

	context Context
	usage   models.Usage

	turns []TurnUsage
	clock turnClock
}

// New returns an empty State.
func New() *State {
	return &State{
		ids:      map[string]bool{},
		replies:  map[models.MessageID]*reply{},
		tools:    map[models.ToolCallID]*Item{},
		protocol: map[models.ToolCallID]bool{},
		running:  map[models.ToolCallID]bool{},
		unended:  map[models.ToolCallID]bool{},
		notes:    map[models.MessageID]string{},
		changed:  map[string]int{},
		seen:     map[string]bool{},
		run:      Run{Activity: ActivityIdle},
		clock:    turnClock{open: -1},
	}
}

// Apply folds one Event in. A stored Event whose Number is not above Head is
// ignored, so a replay is harmless. It reports whether anything a view shows
// changed.
func (s *State) Apply(e gotato.Event) bool {
	h := e.Head()
	if e.Class() == gotato.EventClassStored && h.Number != 0 {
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
func (s *State) applyConversation(e gotato.Event) bool {
	switch e := e.(type) {
	case gotato.ReplyStarted:
		return s.replyStarted(e)
	case gotato.ReasoningDelta:
		return s.reasoningDelta(e)
	case gotato.TextDelta:
		return s.textDelta(e)
	case gotato.ReplyPartKept:
		return s.replyPartKept(e)
	case gotato.ReplyEnded:
		return s.finishReply(e.Message, e.Model, false, e.Time)
	case gotato.ReplyCutOff:
		return s.finishReply(e.Message, "", true, e.Time)
	case gotato.ToolStarted:
		return s.toolStarted(e)
	case gotato.ToolProgress:
		return s.toolProgress(e)
	case gotato.ToolEnded:
		return s.toolEnded(e)
	case gotato.ToolResultCommitted:
		return s.toolResultCommitted(e)
	case gotato.ToolResultSpilled:
		return s.toolResultSpilled(e)
	}
	return false
}

// applySession folds the Events of Runs, messages, notices and compactions.
func (s *State) applySession(e gotato.Event) bool {
	switch e := e.(type) {
	case gotato.RunStarted:
		return s.runStarted(e)
	case gotato.RunEnded:
		return s.runEnded(e)
	case gotato.TurnStarted:
		s.run.Turns++
		return true
	case gotato.TurnEnded:
		s.closeOpen(e.Time)
		s.context.Usage = e.Usage
		return true
	case gotato.ContextBuilt:
		return s.contextBuilt(e)
	case gotato.MessageQueued:
		return s.messageQueued(e)
	case gotato.MessageCommitted:
		return s.messageCommitted(e)
	case gotato.MessageDropped:
		return s.messageDropped(e.MessageID, e.Source, e.Why, e.Time)
	case gotato.MessageRejected:
		return s.messageDropped(e.MessageID, e.Source, e.Why, e.Time)
	case gotato.NoticeCommitted:
		return s.noticeCommitted(e)
	case gotato.SessionCreated:
		s.context.Compactions += len(e.Compactions)
		return len(e.Compactions) > 0
	case gotato.CompactionStarted:
		s.compacting = true
		return true
	case gotato.CompactionFailed:
		s.compacting = false
		return true
	case gotato.CompactionEnded:
		return s.compactionEnded(e)
	}
	return false
}

// Head returns the Number of the last stored Event applied.
func (s *State) Head() uint64 { return s.head }

// Items returns the conversation, in order. The slice is the State's own.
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

// Ledger returns the files read and changed, the tasks started and the skills
// loaded.
func (s *State) Ledger() Ledger {
	return Ledger{
		Changed: slices.Clone(s.ledger.Changed),
		Read:    slices.Clone(s.ledger.Read),
		Tasks:   slices.Clone(s.ledger.Tasks),
		Skills:  slices.Clone(s.ledger.Skills),
	}
}

// activity says what the Run does now.
func (s *State) activity() Activity {
	switch {
	case !s.run.Running:
		return ActivityIdle
	case s.compacting:
		return ActivityCompacting
	case len(s.running) > 0:
		return ActivityRunningTool
	case s.open != nil && s.open.streaming:
		return ActivityStreamingReply
	}
	return ActivityWaitingModel
}

func (s *State) runStarted(e gotato.RunStarted) bool {
	s.run = Run{ID: e.RunID, Running: true, StartedAt: e.Time, Status: gotato.RunStatusRunning}
	s.semantic.Status = ""
	return true
}

func (s *State) runEnded(e gotato.RunEnded) bool {
	s.closeOpen(e.Time)
	clear(s.running)
	s.endOpen(e.Status)
	s.compacting = false
	s.run.ID = e.RunID
	s.run.Running = false
	s.run.EndedAt = e.Time
	s.run.Status = e.Status
	s.run.Turns = int(e.Turns)
	s.run.ToolCalls = int(e.ToolCalls)
	s.usage = addUsage(s.usage, e.Usage)
	s.semantic.reconcile(e.Status)
	if e.Status != gotato.RunStatusCompleted {
		s.add(&Item{Kind: ItemRunEnd, At: e.Time, Status: e.Status, Cause: e.Cause},
			"run_end:"+keyOf(string(e.RunID), e.Number))
	}
	return true
}

func (s *State) contextBuilt(e gotato.ContextBuilt) bool {
	c := &s.context
	c.PrefixStable = c.PrefixHash != "" && c.PrefixHash == e.PrefixHash
	c.PrefixHash = e.PrefixHash
	c.SystemTokens = e.EstimateSystemTokens
	c.ToolDefsTokens = e.EstimateToolDefsTokens
	c.SegmentsTokens = e.EstimateSegmentsTokens
	c.HistoryTokens = e.EstimateHistoryTokens
	c.ToolResultsTokens = e.EstimateToolResultsTokens
	c.TotalTokens = c.SystemTokens + c.ToolDefsTokens + c.SegmentsTokens + c.HistoryTokens + c.ToolResultsTokens
	return true
}

func (s *State) compactionEnded(e gotato.CompactionEnded) bool {
	s.compacting = false
	// History lists every compaction so far; a Checkpoint without it adds one.
	s.context.Compactions = max(s.context.Compactions+1, len(e.History))
	s.add(&Item{Kind: ItemCompaction, At: e.Time, Compaction: e.Compaction}, "compaction:"+keyOf("", e.Number))
	return true
}

func (s *State) noticeCommitted(e gotato.NoticeCommitted) bool {
	item := &Item{Kind: ItemNotice, At: e.Time, Text: models.TextOf(e.Message)}
	if e.Message.Notice != nil {
		item.NoticeKind = e.Message.Notice.Kind
	}
	s.add(item, "notice:"+keyOf(string(e.Message.ID), e.Number))
	return true
}

// add appends item to the conversation under an ID made from base.
func (s *State) add(item *Item, base string) *Item {
	item.ID = s.newID(base)
	s.items = append(s.items, item)
	return item
}

// insertBefore puts item right before next in the conversation, or at the end
// when next is not in it.
func (s *State) insertBefore(item *Item, base string, next *Item) *Item {
	item.ID = s.newID(base)
	i := slices.Index(s.items, next)
	if i < 0 {
		i = len(s.items)
	}
	s.items = slices.Insert(s.items, i, item)
	return item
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
