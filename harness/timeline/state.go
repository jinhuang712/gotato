package timeline

import (
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// State is what a Client shows of one Session, folded from its Events. It is
// not safe for use by several goroutines at once.
type State struct {
	// head is the Number of the last stored Event applied.
	head  uint64
	items []*Item
	ids   map[string]bool
	past  branches

	run Run
	// fresh says the Run in flight has committed no message yet.
	fresh    bool
	usage    models.Usage
	context  Context
	contents contentsBook
	semantic Semantic
	plans    plans

	replies    replyBook
	tools      toolBook
	files      fileBook
	mail       mailbox
	turns      turnLog
	rules      ruleWatch
	compaction compactionWatch
}

// New returns an empty State.
func New() *State {
	return &State{
		ids:      map[string]bool{},
		past:     newBranches(),
		run:      Run{Activity: ActivityIdle},
		replies:  newReplyBook(),
		tools:    newToolBook(),
		files:    newFileBook(),
		mail:     newMailbox(),
		turns:    newTurnLog(),
		contents: newContentsBook(),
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
	turned := s.turns.apply(e, s.run)
	changed := s.applyConversation(e) || s.applyRun(e) || s.applySession(e)
	s.run.Activity = s.activity()
	return turned || changed || s.run.Activity != before
}

// applyConversation folds the Events of replies and tool calls.
func (s *State) applyConversation(e core.Event) bool {
	switch e := e.(type) {
	case core.ReplyStarted:
		s.replies.start(e)
		return false
	case core.ReasoningDelta:
		return s.reasoningDelta(e)
	case core.TextDelta:
		return s.textDelta(e)
	case core.ToolCallOpened:
		return s.replies.callOpened(e)
	case core.ReplyPartKept:
		return s.replyPartKept(e)
	case core.ReplyEnded:
		s.finishReply(e.Message, e.Model, false, e.Time)
		return true
	case core.ReplyCutOff:
		s.finishReply(e.Message, "", true, e.Time)
		return true
	case core.ToolStarted:
		s.run.ToolCalls++
		return s.tools.started(e)
	case core.ToolProgress:
		return s.tools.progress(e)
	case core.ToolEnded:
		return s.tools.ended(e)
	case core.ToolResultCommitted:
		return s.toolResultCommitted(e)
	case core.ToolResultSpilled:
		return s.tools.spilled(e)
	}
	return false
}

// applyRun folds the Events of a Run and its Turns, each of which changes the
// view.
func (s *State) applyRun(e core.Event) bool {
	switch e := e.(type) {
	case core.RunStarted:
		s.runStarted(e)
	case core.RunEnded:
		s.runEnded(e)
	case core.TurnStarted:
		s.run.Turns++
	case core.TurnEnded:
		s.replies.closeOpen(e.Time)
		s.context.Usage = e.Usage
	case core.ContextBuilt:
		s.turns.requestBuilt(e.Parts)
		s.context.recordRequest(e)
		s.contents.requestBuilt(e.Parts)
	default:
		return false
	}
	return true
}

// applySession folds the Events of messages, notices, compactions and rewinds.
func (s *State) applySession(e core.Event) bool {
	switch e := e.(type) {
	case core.MessageQueued:
		return s.mail.queued(e)
	case core.MessageCommitted:
		s.messageCommitted(e)
		return true
	case core.MessageDropped:
		return s.mail.drop(e.MessageID, e.Source, string(e.Why), e.Time)
	case core.MessageRejected:
		return s.mail.drop(e.MessageID, e.Source, string(e.Why), e.Time)
	case core.NoticeCommitted:
		s.noticeCommitted(e)
		return true
	case core.SessionCreated:
		s.context.Compactions += len(e.Compactions)
		s.contents.startFrom(e.Segments, len(e.Messages))
		return len(e.Compactions) > 0
	case core.CompactionStarted:
		s.replies.closeOpen(e.Time)
		s.compaction.start(e.Time)
		return true
	case core.CompactionFailed:
		s.compaction.stop()
		return true
	case core.SessionClaimed:
		// The writer before is gone, and with it a compaction it had not ended.
		cutOff := s.compaction.running
		s.compaction.stop()
		return cutOff
	case core.SegmentClosed:
		s.compaction.closed = e.Segment
		s.segmentClosed(e.Segment)
		return s.contents.segmentClosed(e.Segment)
	case core.CompactionEnded:
		s.compactionEnded(e)
		return true
	case core.SessionRewound:
		s.sessionRewound(e)
		return true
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

// Compacting reports whether a compaction is in flight, in a Run or between two.
func (s *State) Compacting() bool { return s.compaction.running }

// activity says what the Run does now.
func (s *State) activity() Activity {
	switch {
	case !s.run.Running:
		return ActivityIdle
	case s.compaction.running:
		return ActivityCompacting
	case s.tools.waitingSubagents():
		return ActivityWaitingSubagents
	case len(s.tools.running) > 0:
		return ActivityRunningTool
	case s.replies.streaming():
		return ActivityStreamingReply
	}
	return ActivityWaitingModel
}

func (s *State) runStarted(e core.RunStarted) {
	s.run = Run{ID: e.RunID, Running: true, StartedAt: e.Time, Status: core.RunStatusRunning}
	s.fresh = true
}

func (s *State) runEnded(e core.RunEnded) {
	s.replies.closeOpen(e.Time)
	s.tools.runEnded(e.Status, e.Cause)
	s.compaction.running = false
	s.run.ID = e.RunID
	s.run.Running = false
	s.run.EndedAt = e.Time
	s.run.Status = e.Status
	s.run.Turns = int(e.Turns)
	s.run.ToolCalls = int(e.ToolCalls)
	s.usage = s.usage.Add(e.Usage)
	if e.Status != core.RunStatusCompleted {
		s.add(&Item{Kind: ItemRunEnd, At: e.Time, Status: e.Status, Cause: e.Cause, Error: e.Error},
			"run_end:"+keyOf(string(e.RunID), e.Number))
	}
}

func (s *State) messageCommitted(e core.MessageCommitted) {
	s.mail.committed(e.Message.ID)
	starts := s.fresh
	s.fresh = false
	if e.Message.Role != models.RoleUser {
		return
	}
	text, files := contract.SplitAttachments(models.TextOf(e.Message))
	if s.run.Running && e.RunID == s.run.ID {
		s.turns.nextOrigin.addMessage(text, files)
	}
	var agent *contract.AgentEnvelope
	if env, ok := contract.ParseAgentEnvelope(text); ok {
		agent = &env
	}
	item := &Item{Kind: ItemUser, At: e.Time, Source: e.Source, Text: text, Files: files, Agent: agent, Message: e.Message.ID, StartsRun: starts}
	if starts {
		s.past.starts(item, s.items)
	}
	s.add(item, "user:"+keyOf(string(e.Message.ID), e.Number))
	s.rules.askedAnew(item)
}

func (s *State) noticeCommitted(e core.NoticeCommitted) {
	kind, text := "", models.TextOf(e.Message)
	if e.Message.Notice != nil {
		kind = e.Message.Notice.Kind
	}
	if kind != contract.LetterToolsOffered && !s.ruleNotice(kind, text) {
		s.add(&Item{Kind: ItemNotice, At: e.Time, Text: text, NoticeKind: kind}, "notice:"+keyOf(string(e.Message.ID), e.Number))
	}
}

// elapsedMS turns milliseconds into a Duration.
func elapsedMS(ms float64) time.Duration { return time.Duration(ms * float64(time.Millisecond)) }
