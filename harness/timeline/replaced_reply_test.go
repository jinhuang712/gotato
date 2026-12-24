package timeline_test

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// A Turn whose reply broke off and was sent for again used what both replies
// did, and a reply that broke off for good is counted like any other. How fast
// such a Turn was is not known, since that is of one reply.
func TestATurnCountsTheReplyThatWasReplaced(t *testing.T) {
	q := newSeq()
	void := replyMsg("a1", "Hel", "")
	void.Usage = firstUsage
	whole := replyMsg("a2", "Hello", "")
	whole.Usage = secondUsage
	events := []core.Event{
		core.RunStarted{Header: q.stored()},
		core.TurnStarted{Header: q.stored()},
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.ModelRetried{Header: q.stored(), Attempt: 1},
		core.ReplyCutOff{Header: q.stored(), Message: void, Cause: models.CodeModelFailure},
		core.ReplyStarted{Header: q.stored(), MessageID: "a2"},
		core.ReplyEnded{Header: q.stored(), Model: "model-a", Message: whole},
		core.TurnEnded{Header: q.stored(), Usage: firstUsage.Add(secondUsage), ElapsedMS: 4000},
	}
	both := firstUsage.Add(secondUsage)
	for n, want := range map[int]models.Usage{5: firstUsage, 7: both, 8: both} {
		turn := fold(events[:n]).Turns()[0]
		if _, known := timeline.Speed(turn); turn.Usage != want || known {
			t.Errorf("after %d events the Turn used %+v (speed known: %v), want %+v and no speed", n, turn.Usage, known, want)
		}
	}
}

// A reply that was replaced before it had any text has no Event of its own, and
// the end of its Turn says what both used. The speed of that Turn is not known,
// and the size of the Context is that of one request.
func TestATurnCountsTheReplyThatLeftNoEvent(t *testing.T) {
	q := newSeq()
	whole := replyMsg("a2", "Hello", "")
	whole.Usage = models.Usage{InputTokens: 1000, OutputTokens: 100}
	first := models.Usage{InputTokens: 1000, OutputTokens: 40}
	events := []core.Event{
		core.TurnStarted{Header: q.stored()},
		core.ContextBuilt{Header: q.stored(), Parts: []core.ContextPart{{Kind: core.ContextPartKindUser, Tokens: 500}}},
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.ReasoningDelta{Header: q.delta(), MessageID: "a1", Text: "let me see"},
		core.ModelRetried{Header: q.stored(), Attempt: 1},
		core.ReplyStarted{Header: q.stored(), MessageID: "a2"},
	}
	reply := core.ReplyEnded{Header: q.stored(), Message: whole}
	ended := core.TurnEnded{Header: q.stored(), Usage: first.Add(whole.Usage)}
	replied := fold(slices.Concat(events, []core.Event{reply, ended}))
	turn := replied.Turns()[0]
	if _, known := timeline.Speed(turn); turn.Usage != ended.Usage || known {
		t.Errorf("the Turn used %+v (speed known: %v), want %+v and no speed", turn.Usage, known, ended.Usage)
	}
	if size := replied.Context().TotalTokens; size != 1000 {
		t.Errorf("the Context holds %d tokens, want the 1000 of one request", size)
	}
	// No reply says what one of the two requests used.
	if size := fold(append(events, ended)).Context().TotalTokens; size != 500 {
		t.Errorf("after an interrupt the Context holds %d tokens, want the 500 estimated", size)
	}
}
