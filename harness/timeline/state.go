package timeline

import (
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/wording"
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
	fresh bool
	// context holds estimates; Context gives them in the provider's tokens.
	context  Context
	request  RequestUsage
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
// ignored, so a replay is harmless.
func (s *State) Apply(e core.Event) {
	h := e.Head()
	head, again := contract.Advance(s.head, e.Class(), h.Number)
	if again {
		// [CONTRACT] a stored Event replayed on reattach is folded in once.
		return
	}
	s.head = head
	// Each kind of Event is of one of the three below; the ledger reads the Run as it stood before.
	s.turns.apply(e, s.run)
	s.request.Apply(e)
	s.applyConversation(e)
	s.applyRun(e)
	s.applySession(e)
	s.run.Activity = s.activity()
}

// applyConversation folds the Events of replies and tool calls.
func (s *State) applyConversation(e core.Event) {
	switch e := e.(type) {
	case core.ReplyStarted:
		s.replies.start(e)
	case core.ReasoningDelta:
		s.reasoningDelta(e)
	case core.TextDelta:
		s.textDelta(e)
	case core.ToolCallOpened:
		s.replies.callOpened(e)
	case core.ReplyPartKept:
		s.replyPartKept(e)
	case core.ReplyEnded:
		s.requestCounted()
		s.replyEnded(e)
	case core.ReplyCutOff:
		s.requestCounted()
		s.replyCutOff(e)
	case core.ToolStarted:
		s.run.ToolCalls++
		s.tools.started(e)
	case core.ToolProgress:
		s.tools.progress(e)
	case core.ToolEnded:
		s.tools.ended(e)
	case core.ToolResultCommitted:
		s.toolResultCommitted(e)
	}
}

// applyRun folds the Events of a Run and its Turns.
func (s *State) applyRun(e core.Event) {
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
		s.requestCounted()
	case core.ContextBuilt:
		s.turns.requestBuilt(e.Parts)
		s.context.recordRequest(e)
		s.contents.requestBuilt(e.Parts)
	}
}

// applySession folds the Events of messages, notices, compactions and rewinds.
func (s *State) applySession(e core.Event) {
	switch e := e.(type) {
	case core.MessageQueued:
		s.mail.queued(e)
	case core.MessageCommitted:
		s.messageCommitted(e)
	case core.MessageDropped:
		s.mail.drop(e)
	case core.NoticeCommitted:
		s.noticeCommitted(e)
	case core.SessionCreated:
		s.context.Compactions += len(e.Compactions)
		s.contents.startFrom(e.Segments, len(e.Messages))
	case core.CompactionStarted:
		s.replies.closeOpen(e.Time)
		s.compaction.running = true
	case core.CompactionFailed, core.SessionClaimed:
		// One who claims the Session finds the writer before gone, and with it a compaction it had not ended.
		s.compaction.running = false
	case core.SegmentClosed:
		s.compaction.closed = e.Segment
		s.segmentClosed(e.Segment)
		s.contents.segmentClosed(e.Segment)
	case core.CompactionEnded:
		s.compactionEnded(e)
	case core.SessionRewound:
		s.sessionRewound(e)
	}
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

// Context returns what the last request held.
func (s *State) Context() Context { return s.context.at(s.contents.now.Rate) }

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
	case s.request.goesAgain:
		return ActivityWaitingProvider
	}
	return ActivityWaitingModel
}

func (s *State) runStarted(e core.RunStarted) {
	s.run = Run{ID: e.RunID, Running: true, StartedAt: e.Time, Status: core.RunStatusRunning}
	s.fresh = true
	s.mail.runStarted()
}

func (s *State) runEnded(e core.RunEnded) {
	s.replies.closeOpen(e.Time)
	s.tools.runEnded(e.Status)
	s.compaction.running = false
	s.run.ID = e.RunID
	s.run.Running = false
	s.run.EndedAt = e.Time
	s.run.Status = e.Status
	s.run.Turns = int(e.Turns)
	s.run.ToolCalls = int(e.ToolCalls)
	if e.Status != core.RunStatusCompleted || s.unanswered() {
		s.add(&Item{Kind: ItemRunEnd, At: e.Time, Status: e.Status, Cause: e.Cause, Error: e.Error},
			"run_end:"+keyOf(string(e.RunID), e.Number))
	}
}

// unanswered reports whether the model said nothing since the person wrote, in
// a Run that ends.
func (s *State) unanswered() bool {
	for _, it := range slices.Backward(s.items) {
		switch it.Kind {
		case ItemUser:
			if it.From == nil {
				return true
			}
		case ItemReply:
			if strings.TrimSpace(it.Text) != "" {
				return false
			}
		case ItemRunEnd:
			return false
		}
	}
	return false
}

func (s *State) messageCommitted(e core.MessageCommitted) {
	s.mail.take(e.Message.ID)
	starts := s.fresh
	s.fresh = false
	if e.Message.Role != models.RoleUser {
		return
	}
	said := wording.Read(e.Message)
	if s.run.Running && e.RunID == s.run.ID {
		s.turns.nextOrigin.addMessage(said.Words)
	}
	item := &Item{Kind: ItemUser, At: e.Time, Source: e.Source, Text: said.Words, Files: said.Files, From: said.From, Message: e.Message.ID, StartsRun: starts}
	if starts {
		s.past.starts(item, s.items)
	}
	s.add(item, "user:"+keyOf(string(e.Message.ID), e.Number))
	s.rules.askedAnew(item)
}

func (s *State) noticeCommitted(e core.NoticeCommitted) {
	kind := ""
	if e.Message.Notice != nil {
		kind = e.Message.Notice.Kind
	}
	if kind != contract.LetterToolsOffered && !s.ruleNotice(kind, e.Message) {
		s.add(&Item{Kind: ItemNotice, At: e.Time, Text: models.TextOf(e.Message), NoticeKind: kind}, "notice:"+keyOf(string(e.Message.ID), e.Number))
	}
}

// elapsedMS turns milliseconds into a Duration.
func elapsedMS(ms float64) time.Duration { return time.Duration(ms * float64(time.Millisecond)) }
