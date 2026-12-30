package record

import (
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// unsettled is what a writer that stopped left open besides its Run, as the
// reader of its log found it. The Context holds the answers and the Cut-off
// replies already; whoever writes the Record next makes all of it facts
// (settle), so the read-back tools find in the log what the model was shown.
type unsettled struct {
	// answers are the results repair gave the open Run's last Tool calls.
	answers []models.Message
	// cutOff are the replies that were streaming, as Cut-off replies.
	cutOff []models.Message
	// queued are the user messages it had accepted and not committed, but for
	// those that a live inbox of the host holds (stillWaiting).
	queued []core.PendingMessage
}

// settlement says why what a Run left open is settled: the reason its queued
// messages are dropped for, and what the results of its Tool calls read.
type settlement struct {
	why core.DropWhy
	// stopped answers a call that started and has no result, and notRun one that
	// never started.
	stopped, notRun string
}

const (
	// StoppedToolResult answers a call that started and has no result in the log.
	// [CONTRACT] it does not say that the tool never finished, since a tool can finish and its result not be stored.
	StoppedToolResult = "No result was recorded for this tool call. Whether the tool took effect is unknown."
	// notRunToolResult answers a call that never started.
	notRunToolResult = "This tool call was not run."

	// forkedToolResult and forkedNotRunToolResult answer the same two calls in
	// a fork: the writer of the parent may be alive and about to answer them.
	forkedToolResult       = "No result was recorded for this tool call when the Session was forked. Whether the tool took effect is unknown."
	forkedNotRunToolResult = "This tool call had not started when the Session was forked."
)

// writerGone settles what a writer that stopped left.
func writerGone() settlement {
	return settlement{why: core.DropWhyWriterGone, stopped: StoppedToolResult, notRun: notRunToolResult}
}

// forked settles, in a fork, what was going on in the parent.
func forked() settlement {
	return settlement{why: core.DropWhyForked, stopped: forkedToolResult, notRun: forkedNotRunToolResult}
}

// text is what result reads.
func (how settlement) text(result models.ToolResult) string {
	if result.Executed {
		return how.stopped
	}
	return how.notRun
}

// answer returns the failed result that stands in for the one call, a Tool call
// of reply, never got. Its Code is the cause its Run ends with, so a program
// tells it from the result of a Tool that failed without reading its text. Its
// ID comes from the reply and the call, so every load works out the same
// Message, and a CallID that a model uses again gives another one.
func (how settlement) answer(reply models.Message, call models.ToolCallID, started bool) models.Message {
	result := models.ToolResult{CallID: call, Status: models.ToolResultStatusFailed, Code: codeInterrupted, Executed: started}
	result.SafeError = how.text(result)
	return models.Message{
		ID:         models.MessageID("repair-" + string(reply.ID) + "-" + string(call)),
		RunID:      reply.RunID,
		Role:       models.RoleToolResult,
		Parts:      []models.ContentPart{{Kind: models.ContentKindText, Text: result.SafeError}},
		ToolResult: &result,
	}
}

// reword gives each of answers, which messages holds, the text of how. The
// Messages are changed in place.
func (how settlement) reword(messages, answers []models.Message) {
	for _, answer := range answers {
		result := *answer.ToolResult
		result.SafeError = how.text(result)
		answer.ToolResult = &result
		answer.Parts = []models.ContentPart{{Kind: models.ContentKindText, Text: result.SafeError}}
		messages[indexOf(messages, answer.ID)] = answer
	}
}

func indexOf(messages []models.Message, id models.MessageID) int {
	return slices.IndexFunc(messages, func(m models.Message) bool { return m.ID == id })
}

// settle writes, as facts, what the last writer of the Record left open: the
// answers of its Run's Tool calls, the Cut-off replies, the messages it had
// queued, which are gone with it, and the end of the Run. The Messages are
// written in the order the Context holds them, so a load reads the same one.
func (s *Record) settle(how settlement) {
	left := s.left
	s.left = unsettled{}
	how.reword(s.messages, left.answers)
	for _, was := range left.answers {
		answer := s.messages[indexOf(s.messages, was.ID)].Clone()
		s.commit(core.ToolResultCommitted{Header: s.headerOf(answer.RunID), Message: answer, CallID: answer.ToolResult.CallID, Status: answer.ToolResult.Status})
	}
	for _, cut := range left.cutOff {
		s.tellCutOff(cut)
	}
	for _, queued := range left.queued {
		s.commit(core.MessageDropped{Header: s.headerOf(queued.RunID), MessageID: queued.MessageID, Source: queued.Source, Why: how.why})
	}
	if running := s.totals.running; running != "" {
		s.commit(core.RunEnded{Header: s.headerOf(running), Status: core.RunStatusFailed, Cause: codeInterrupted})
	}
}

// stillWaiting returns the IDs present in both the live inboxes and this
// Record's queue. A claim leaves those messages for the following Run, and
// drops every other one of the queue: no Run is left to take it. Each call
// starts over, so the one before a claim is given the IDs of all the inboxes.
func stillWaiting(s *Record, ids []models.MessageID) []models.MessageID {
	s.mu.Lock()
	defer s.mu.Unlock()
	var waits []models.MessageID
	// [DATA-LOSS] it is read from the queue each time: a copy that stays in memory between two claims was not loaded, and an earlier claim that failed has settled nothing.
	s.left.queued = nil
	for _, pending := range s.queued {
		if slices.Contains(ids, pending.MessageID) {
			waits = append(waits, pending.MessageID)
		} else {
			s.left.queued = append(s.left.queued, pending)
		}
	}
	return waits
}

// headerOf is the Header of an Event the Record itself produces for a Run.
func (s *Record) headerOf(runID models.RunID) core.Header {
	header := s.header()
	header.RunID = runID
	return header
}

// tellCutOff writes cut, a Cut-off reply the last writer left, and the notice
// that tells the model the reply stops there.
func (s *Record) tellCutOff(cut models.Message) {
	written := s.commit(core.ReplyCutOff{Header: s.header(), Message: cut.Clone(), Cause: codeInterrupted})
	if notice, told := s.noteCutOff(cut, written.Head().Number); told {
		s.commit(core.NoticeCommitted{Header: s.header(), Message: notice.Clone()})
	}
}

// noteCutOff puts after cut, a Cut-off reply of the Context, the notice that
// tells the model the reply stops there: the model is sent a Cut-off reply only
// with that notice (core.ForModel). causedBy is the number of the Entry that
// holds the reply. A reply of white space alone gets none, and told is false.
func (s *state) noteCutOff(cut models.Message, causedBy uint64) (notice models.Message, told bool) {
	notice, told = cutOffNotice(cut, codeInterrupted, false)
	if !told {
		return notice, false
	}
	notice.ID = cut.ID + "-cut-off"
	notice.Notice.CausedBy = causedBy
	s.messages = slices.Insert(s.messages, indexOf(s.messages, cut.ID)+1, notice)
	return notice, true
}
