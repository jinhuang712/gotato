package compaction_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"
)

// talk is a conversation with no tool calls, whose replies are each too short to
// be folded.
type talk struct {
	t   *testing.T
	rec *record.Record
	c   compaction.Compactor
	n   int
}

// The size of one exchange of a talk: a question of 100 tokens and a reply of 600.
const (
	talkQuestion = 400
	talkReply    = 2400
)

// say adds exchanges until tokens more are said.
func (k *talk) say(tokens int) {
	k.t.Helper()
	for said := 0; said < 4*tokens; said += talkQuestion + talkReply {
		k.n++
		question := models.UserMessage(fmt.Sprintf("question %d %s", k.n, strings.Repeat("q", talkQuestion)))
		reply := models.AssistantMessage(fmt.Sprintf("answer %d %s", k.n, strings.Repeat("a", talkReply)))
		reply.StopReason = models.StopReasonEndTurn
		for i, message := range []models.Message{question, reply} {
			message.ID, message.RunID = models.MessageID(fmt.Sprintf("m%d-%d", k.n, i)), models.RunID(fmt.Sprint("r", k.n))
			if err := k.rec.Append(message); err != nil {
				k.t.Fatal(err)
			}
		}
	}
}

// compactPast compacts once tokens more are said.
func (k *talk) compactPast(tokens int) []core.Segment {
	k.t.Helper()
	k.say(tokens)
	mustCompact(k.t, k.rec, k.c, compaction.CompactConfig{})
	return k.rec.Segments()
}

// saysIn is the text of a Segment's Messages.
func saysIn(segment core.Segment) string {
	var out []string
	for _, message := range segment.Messages {
		out = append(out, models.TextOf(message))
	}
	return strings.Join(out, "\n")
}

// A talk has no tool results to leave out, so its Segment keeps the newest of
// it word for word, the person's own words from before, and a ref for a reply
// it leaves out.
func TestASegmentKeepsTheNewestOfALongTalk(t *testing.T) {
	t.Parallel()
	for name, recap := range map[string]compaction.RecapWriter{"with a Recap": numberedRecap{}, "with none": nil} {
		t.Run(name, func(t *testing.T) {
			k := &talk{t: t, rec: record.New(record.WithID("talk")), c: compaction.Compactor{WindowTokens: 200_000, Recap: recap}}
			segment := k.compactPast(180_000)[0]
			if got, most := compaction.EstimateTokens(segment.Messages), k.c.EffectiveBudget()/2; got > most || got < most*3/4 {
				t.Errorf("the Segment holds %d tokens, want up to %d", got, most)
			}
			says, newest := saysIn(segment), k.n-1
			for _, want := range []string{
				fmt.Sprintf("question %d ", newest), fmt.Sprintf("answer %d ", newest), fmt.Sprintf("answer %d ", newest-3),
				fmt.Sprintf("question %d ", newest-12), "left out: msg:m",
			} {
				if !strings.Contains(says, want) {
					t.Errorf("the Segment lacks %q", want)
				}
			}
			if strings.Contains(says, fmt.Sprintf("answer %d ", newest-12)) || strings.Contains(says, "question 1 ") {
				t.Error("the Segment keeps an old reply, or the first question of hundreds")
			}
		})
	}
}

// With no Recap the lines of one long Run are cut to fit, the newest kept, and
// do not go as a whole.
func TestALongRunWithNoRecapKeepsItsNewestLines(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.user("r1", "check every batch", 1)
	for i := range 90 {
		f.calls("r1", "", 2, nil, fmt.Sprintf(`c%d payments.get_batch {"batch_id":"B-%d","note":"%s"}`, i, i, strings.Repeat("n", 150)))
	}
	f.reply("r1", "all checked", 3)
	f.user("r2", "thanks", 4)
	f.reply("r2", "welcome", 5)
	mustCompact(t, f.rec, compaction.Compactor{SegmentBudgetTokens: 8000}, compaction.CompactConfig{})
	segment := f.rec.Segments()[0]
	says := saysIn(segment)
	if !strings.Contains(says, "[result:c89]") || strings.Contains(says, "[result:c0]") || !strings.Contains(says, "all checked") {
		t.Errorf("the Segment says %.1500s", says)
	}
	if got := compaction.EstimateTokens(segment.Messages); got > 4000 {
		t.Errorf("the Segment holds %d tokens, want up to 4000", got)
	}
}

// The second Segment leaves the first as it was, and once they pass their
// budget the oldest merge and the newest stays.
func TestTheNewestSegmentOfATalkStaysWhole(t *testing.T) {
	t.Parallel()
	k := &talk{t: t, rec: record.New(record.WithID("talk")), c: compaction.Compactor{WindowTokens: 200_000, Recap: numberedRecap{}}}
	first := saysIn(k.compactPast(180_000)[0])
	if got := k.compactPast(160_000); len(got) != 2 || saysIn(got[0]) != first {
		t.Fatalf("after the second compaction there are %d Segments, the first as it was: %v", len(got), saysIn(got[0]) == first)
	}
	got := k.compactPast(160_000)
	if len(got) != 2 || len(got[0].Merged) != 2 || len(got[1].Merged) != 0 || !strings.Contains(saysIn(got[1]), fmt.Sprintf("answer %d ", k.n-1)) {
		t.Fatalf("after the third compaction there are %d Segments, the first of %v", len(got), got[0].Merged)
	}
}

// A talk that fills its ceiling goes on: the compaction before the next call
// brings it under.
func TestALongTalkGoesOnPastItsCeiling(t *testing.T) {
	t.Parallel()
	k := &talk{t: t, rec: record.New(record.WithID("talk")), c: compaction.Compactor{CeilingTokens: 20_000, SegmentBudgetTokens: 4000, Recap: numberedRecap{}}}
	k.say(21_000)
	prompt := models.UserMessage("and now?")
	prompt.ID, prompt.RunID = "now", "now"
	if err := k.rec.Append(prompt); err != nil {
		t.Fatal(err)
	}
	prepared, err := compaction.AutoCompact(k.rec, k.c).PrepareTurn(context.Background(), core.PendingTurn{RunID: "now", Turn: 1})
	if err != nil || !prepared.Changed {
		t.Fatalf("prepared %+v, %v", prepared, err)
	}
}
