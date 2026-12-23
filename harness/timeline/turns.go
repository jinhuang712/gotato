package timeline

import (
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// turnLog keeps the usage row of every model request.
type turnLog struct {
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
}

func newTurnLog() turnLog { return turnLog{clock: turnClock{open: -1}} }

// LiveSpeed returns the streaming timing of the reply in flight.
func (s *State) LiveSpeed() LiveSpeed { return s.turns.clock.live }

// Turns returns one row per Turn, oldest first.
func (s *State) Turns() []TurnUsage {
	return slices.DeleteFunc(s.Requests(), func(t TurnUsage) bool { return t.Number == 0 })
}

// Requests returns one row per Turn and per request of a compaction, in the
// order they were sent: all the conversation paid for.
func (s *State) Requests() []TurnUsage { return slices.Clone(s.turns.requests) }

// Compacted reports whether a compaction ended since the last Turn started:
// the next request sends another prompt. A compaction inside a Turn is on the
// Turn's row.
func (s *State) Compacted() bool { return s.turns.compacted }

// apply folds the Events that make the usage ledger, where run is the Run as
// it stood before e.
func (l *turnLog) apply(e core.Event, run Run) bool {
	switch e := e.(type) {
	case core.RunStarted, core.SessionRewound:
		l.nextOrigin = RequestOrigin{}
		return false
	case core.TurnStarted:
		l.start(e, run.ID)
	case core.ReplyStarted:
		l.clock.startReply(l.openTurn(), e.Time)
	case core.TextDelta, core.ReasoningDelta, core.ReplyPartKept:
		l.clock.piece(l.openTurn(), e)
	case core.ReplyEnded:
		l.clock.calls = e.Message.ToolCalls
		l.answered(e.Model)
		l.clock.finishReply(l.openTurn(), e)
	case core.ReplyCutOff:
		l.clock.live = LiveSpeed{}
	case core.CompactionStarted:
		l.clock.live = LiveSpeed{}
	case core.CompactionFailed:
		l.recapUsed(recapRecord{
			run: compactionRun(e.RunID, run), at: e.Time, usage: e.RecapUsage,
			elapsed: elapsedMS(e.ElapsedMS), failed: true, cause: e.Cause,
		})
	case core.TurnEnded:
		if t := l.openTurn(); t != nil {
			t.Usage, t.Elapsed = e.Usage, elapsedMS(e.ElapsedMS)
		}
		l.clock = turnClock{open: -1}
	case core.RunEnded:
		l.clock = turnClock{open: -1}
		l.nextOrigin = RequestOrigin{}
	default:
		return false
	}
	return true
}

// start opens the row of a Turn. The inputs collected are its origin only when
// it is of the Run in flight, which is run.
func (l *turnLog) start(e core.TurnStarted, run models.RunID) {
	var origin RequestOrigin
	if e.RunID == run {
		origin = l.nextOrigin
	}
	l.nextOrigin = RequestOrigin{}
	l.clock = turnClock{open: len(l.requests)}
	l.turns++
	l.requests = append(l.requests, TurnUsage{Number: l.turns, Run: e.RunID, Turn: e.Turn, Compacted: l.compacted, Origin: origin})
	l.compacted = false
}

// requestBuilt sizes the request of the Turn in flight. A request rebuilt
// after compaction or an overflow replaces the old one.
func (l *turnLog) requestBuilt(parts []core.ContextPart) {
	if t := l.openTurn(); t != nil {
		t.Request = requestOf(parts)
	}
}

// noteResult keeps the committed batch that feeds the next Turn, where run is
// the Run in flight and item the Item of the call.
func (l *turnLog) noteResult(e core.ToolResultCommitted, run models.RunID, item *Item) {
	t := l.openTurn()
	// [CONTRACT] a late result for an ended Run cannot identify the next request.
	if t == nil || e.RunID != run || e.RunID != t.Run || e.Turn != t.Turn {
		return
	}
	origin := &l.nextOrigin
	origin.ToolResults++
	if origin.ToolID != "" && origin.ToolID != contract.ToolUpdateSession {
		return
	}
	// [CONTRACT] a provider may reuse a CallID outside this reply's batch.
	i := slices.IndexFunc(l.clock.calls, func(call models.ToolCall) bool { return call.ID == e.CallID })
	if i < 0 {
		return
	}
	origin.ToolID = l.clock.calls[i].ToolID
	if origin.ToolID == contract.ToolUpdateSession {
		return
	}
	// The Item names a skill's own tool as the loading of a skill.
	origin.ToolID, origin.Recap = item.Tool.ToolID, item.Tool.Recap()
	switch origin.ToolID {
	case contract.ToolRead, contract.ToolView, contract.ToolWrite, contract.ToolEdit, contract.ToolLoadSkill:
		origin.Subject = item.Tool.Summary
	}
}

func compactionRun(runID models.RunID, run Run) models.RunID {
	// [CONTRACT] the compactor can emit a Session-scoped event during a Run.
	if runID == "" && run.Running {
		return run.ID
	}
	return runID
}

// answered names the model that answered the Turn in flight. The requests of
// the compactions made for that Turn went to the same model: the Run's.
func (l *turnLog) answered(model string) {
	t := l.openTurn()
	if t == nil || model == "" {
		return
	}
	t.Model = model
	for i := l.clock.open - 1; i >= 0; i-- {
		row := &l.requests[i]
		if row.Run != t.Run || (row.Number != 0 && row.Model != "") {
			break
		}
		if row.Number == 0 {
			row.Model = model
		}
	}
}

// compactionSeen marks the Turn after a compaction, or the Turn in flight
// when the compaction came inside it. A compaction may be done with no model,
// which leaves no row, so the Turn carries the fact.
func (l *turnLog) compactionSeen() {
	if t := l.openTurn(); t != nil {
		t.Compacted = true
		return
	}
	l.compacted = true
}

type recapRecord struct {
	segment      int
	run          models.RunID
	at           time.Time
	usage        *models.Usage
	elapsed      time.Duration
	replyElapsed time.Duration
	failed       bool
	cause        models.ErrorCode
}

// recapUsed adds a compaction's reported usage before the open Turn, if any.
// The last known model is used until a reply in the Run names its model.
func (l *turnLog) recapUsed(rec recapRecord) {
	if rec.usage == nil {
		return
	}
	row := TurnUsage{
		Run: rec.run, Usage: *rec.usage, StartedAt: rec.at,
		Elapsed: rec.elapsed, ReplyElapsed: rec.replyElapsed,
		Failed: rec.failed, Cause: rec.cause, Origin: RequestOrigin{Segment: rec.segment},
	}
	for _, t := range slices.Backward(l.requests) {
		if t.Model != "" {
			row.Model = t.Model
			break
		}
	}
	if l.openTurn() == nil {
		l.requests = append(l.requests, row)
		return
	}
	l.requests = slices.Insert(l.requests, l.clock.open, row)
	l.clock.open++
}

// openTurn is the Turn in flight, or nil.
func (l *turnLog) openTurn() *TurnUsage {
	if l.clock.open < 0 || l.clock.open >= len(l.requests) {
		return nil
	}
	return &l.requests[l.clock.open]
}
