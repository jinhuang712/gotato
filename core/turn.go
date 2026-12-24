package core

import (
	"strings"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// turn is one Turn of a Run as it goes: its request, and what its reply said.
type turn struct {
	run       *run
	started   time.Time
	request   turnBuild
	assistant models.Message // the reply, with its Usage
	usage     models.Usage   // what all the requests of the Turn used together
	text      uint64         // bytes of text in the reply
	reasoning uint64         // bytes of reasoning in the reply
}

// used counts what one request of the Turn used, for the Turn and for its Run.
func (t *turn) used(usage models.Usage) {
	t.usage, t.run.usage = t.usage.Add(usage), t.run.usage.Add(usage)
}

// ended is the TurnEnded Event of the Turn, which stopped for stop.
func (t *turn) ended(stop models.StopReason) TurnEnded {
	return TurnEnded{
		Header: t.run.header(), StopReason: stop, Usage: t.usage,
		ElapsedMS: millis(time.Since(t.started)), TextBytes: t.text, ReasoningBytes: t.reasoning,
	}
}

// commitReply commits the reply of the Turn, and returns the number of its
// Event.
func (t *turn) commitReply() (uint64, *models.RuntimeError) {
	r := t.run
	calls := t.assistant.ToolCalls
	ended := func(header Header, reply models.Message) Event {
		return ReplyEnded{Header: header, Message: reply, Model: reply.Model, StopReason: reply.StopReason, ToolCalls: len(calls)}
	}
	if err := r.commit(t.assistant, ended); err != nil {
		return 0, err
	}
	r.batch = openBatch{calls: calls}
	return r.s.flushNumbered(r.ctx, EventKindReplyEnded)
}

// afterModelError settles a Turn whose Model call failed: an Interrupt cut it
// short and the Run goes on, or it returns the Model's error, which fails the
// Run.
func (t *turn) afterModelError(modelErr *models.RuntimeError) *models.RuntimeError {
	r := t.run
	if modelErr.Code == models.CodeCanceled && r.ctx.Err() == nil && r.s.inbox.interrupting() {
		// An Interrupt cut the call short: the text it had sent is kept as
		// a Cut-off reply, and the Interrupt starts the next Turn.
		if err := t.keepCutOff(modelErr.Code, true); err != nil {
			return err
		}
		r.s.stage(t.ended(models.StopReasonCutOff))
		_, failure := r.commitTaken(r.s.inbox.takeBetweenTurns())
		return failure
	}
	// The text the Model sent before its stream broke is committed, so the
	// Transcript keeps it; the Run still fails as it did.
	// [LIMITATION] the Run fails with the model's error either way; a Cut-off reply that cannot be written is not reported beside it.
	_ = t.keepCutOff(modelErr.Code, modelErr.Code == models.CodeCanceled && r.stopAsked())
	return modelErr
}

// keepCutOff commits the text a reply had sent when its model call ended as
// cause, as a Cut-off reply, and after it the notice that tells the model why
// the reply stops there (cutOffNotice). ForModel sends a Cut-off reply only
// with that notice, so a failed write in between leaves the reply unsent.
func (t *turn) keepCutOff(cause models.ErrorCode, asked bool) *models.RuntimeError {
	r := t.run
	if t.assistant.StopReason != models.StopReasonCutOff {
		return nil
	}
	if err := r.commit(t.assistant, cutOffBy(cause)); err != nil {
		return err
	}
	number, err := r.s.flushNumbered(r.ctx, EventKindReplyCutOff)
	if err != nil {
		return err
	}
	notice, told := cutOffNotice(t.assistant, cause, asked)
	if !told {
		return nil
	}
	return r.say(notice, number)
}

// cutOffBy builds the ReplyCutOff of a reply whose model call ended as cause.
func cutOffBy(cause models.ErrorCode) func(Header, models.Message) Event {
	return func(header Header, reply models.Message) Event {
		return ReplyCutOff{Header: header, Message: reply, Cause: cause}
	}
}

// endAnswerTurn ends a Turn whose reply asked for no Tool: the Run settles on
// it unless a TurnStopper, a queued message or the output limit says
// otherwise. replyNumber is the number of the reply's Event.
func (t *turn) endAnswerTurn(replyNumber uint64) (*answer, *models.RuntimeError) {
	r := t.run
	r.s.stage(t.ended(t.assistant.StopReason))
	// A TurnStopper runs after TurnEnded and before continuation
	// selection. A stop preserves the Turn and settles the Run.
	decision, failure := t.stop(nil)
	if failure != nil {
		return nil, failure
	}
	if decision.Stop {
		return &answer{message: t.assistant, stopped: decision}, nil
	}
	// Safe boundary at settlement: Steer and FollowUp both apply here.
	injected, failure := r.takeFrom(r.s.inbox.takeAtSettlement)
	if failure != nil || injected {
		return nil, failure
	}
	// A Turn cut off at the output limit before any Tool Call is not an
	// answer: the Model ran out of room, often while reasoning. Within the
	// configured bound the Run continues instead of settling on it.
	if t.assistant.StopReason == models.StopReasonMaxTokens && r.truncatedContinuations < r.s.def.limits.MaxTruncatedContinuations {
		r.truncatedContinuations++
		return nil, r.say(continueNotice(t.assistant), replyNumber)
	}
	return &answer{message: t.assistant}, nil
}

// continueNotice is the notice a Run goes on with after cut, a reply that hit
// the output limit. It says where the reply stopped: one cut in its text goes
// on from there, and one that held none is asked for less reasoning. It is a
// notice and not a user Message, so it starts no Round, and a reply cut in its
// text keeps the reasoning before the text. One that held reasoning alone is not
// sent, since a provider takes no reasoning that nothing follows.
func continueNotice(cut models.Message) models.Message {
	text := TruncatedContinuationText
	if strings.TrimSpace(models.TextOf(cut)) != "" {
		text = TruncatedContinuationMidText
	}
	return newNotice(models.NoticeSourceGotato, NoticeContinue, text)
}

// endToolTurn runs the Tool calls of a Turn's reply and ends the Turn: the Run
// goes on to the next Turn unless a TurnStopper stops it.
func (t *turn) endToolTurn() (*answer, *models.RuntimeError) {
	r := t.run
	settled, failure := t.runToolBatch()
	if failure != nil {
		return nil, failure
	}
	turnEnded := t.ended(models.StopReasonToolCalls)
	turnEnded.ToolCalls, turnEnded.Tools = len(t.assistant.ToolCalls), settled.outcomes
	r.s.stage(turnEnded)
	decision, failure := t.stop(settled.results)
	if failure != nil {
		return nil, failure
	}
	if decision.Stop {
		return &answer{message: t.assistant, stopped: decision}, nil
	}
	return nil, r.boundary()
}

// stop asks the TurnStoppers whether the Run stops after this Turn. results are
// those of its Tool calls; a Turn that had none stopped as its reply did.
func (t *turn) stop(results []models.ToolResult) (StopDecision, *models.RuntimeError) {
	r := t.run
	reason := t.assistant.StopReason
	if len(t.assistant.ToolCalls) > 0 {
		reason = models.StopReasonToolCalls
	}
	return r.s.def.extensions.stopTurn(r.ctx, TurnSnapshot{
		SessionID: r.s.def.id, RunID: r.id, Turn: r.turn, Assistant: t.assistant.Clone(), ToolResults: results, StopReason: reason,
	})
}
