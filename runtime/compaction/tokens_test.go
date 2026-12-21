package compaction_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// pendingAfter is whether a Session whose last reply answered a request of
// prompt, which the provider counted input tokens, is past the ceiling once a
// message of tail bytes came after the reply.
func pendingAfter(t *testing.T, ceiling int, prompt string, input uint64, tail int) bool {
	t.Helper()
	rec := record.New(record.WithID("rate"))
	question := models.UserMessage(prompt)
	question.ID = "m1"
	reply := models.AssistantMessage("ok")
	reply.ID, reply.Usage = "m2", models.Usage{InputTokens: input}
	after := models.UserMessage(strings.Repeat("y", tail))
	after.ID = "m3"
	for _, message := range []models.Message{question, reply, after} {
		if err := rec.Append(message); err != nil {
			t.Fatal(err)
		}
	}
	_, due := compaction.AutoCompact(rec, compaction.Compactor{CeilingTokens: ceiling, SoftCeilingTokens: -1}).PendingFor(models.ModelRequest{})
	return due
}

// What came after the last reply counts at the rate the provider counted the
// request the reply answered: 400 tokens for its 800 bytes make the 4,000
// bytes after it 2,000 tokens, where 4 bytes a token would make them 1,000.
func TestWhatCameAfterTheLastReplyCountsAtTheProvidersRate(t *testing.T) {
	t.Parallel()
	if !pendingAfter(t, 2000, strings.Repeat("x", 800), 400, 4000) {
		t.Fatal("400 + 2,000 tokens is not past a ceiling of 2,000")
	}
	if pendingAfter(t, 2500, strings.Repeat("x", 800), 400, 4000) {
		t.Fatal("400 + 2,000 tokens is past a ceiling of 2,500")
	}
}

// A provider counts tokens of its own beside a small request, so its rate runs
// high; what came after counts at most a token a byte.
func TestWhatCameAfterASmallRequestCountsAtMostATokenAByte(t *testing.T) {
	t.Parallel()
	if pendingAfter(t, 6000, "hi", 1000, 4000) {
		t.Fatal("1,000 tokens for 2 bytes made the 4,000 bytes after them past a ceiling of 6,000")
	}
}

// countedTurns are n Turns of one Run with 400 estimated tokens each, after which
// the provider counted perTurn tokens more, and 9,000 of its own from the start.
func countedTurns(n, perTurn int) []models.Message {
	var out []models.Message
	for i := range n {
		reply := models.AssistantMessage(strings.Repeat("x", 1600))
		reply.RunID, reply.Usage = "r1", models.Usage{InputTokens: uint64(9000 + i*perTurn)}
		out = append(out, reply)
	}
	return out
}

// The rate is taken between two counts, so what a provider adds of its own does
// not raise it. It is never below 1, nor above a token a byte.
func TestTheTokenRateIsTakenBetweenTwoCounts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		turns []models.Message
		want  float64
	}{
		{"no count", []models.Message{models.UserMessage("hi")}, 1},
		{"one count", countedTurns(1, 800), 1},
		{"twice the estimate", countedTurns(10, 800), 2},
		{"below the estimate", countedTurns(10, 100), 1},
		{"past a token a byte", countedTurns(10, 9000), 4},
	} {
		if got := compaction.TokenRate(tc.turns); got != tc.want {
			t.Errorf("%s: rate = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The kept tail is 20K tokens as the provider counts them: at twice the
// estimate it keeps half as many Turns.
func TestTheKeptTailIsCountedAtTheProvidersRate(t *testing.T) {
	t.Parallel()
	turns := countedTurns(100, 800)
	for rate, want := range map[float64]int{0: 50, 1: 50, 2: 25} {
		cut := compaction.TailBudget{}.Cut(turns, compaction.CutInfo{WindowTokens: 200_000, TokenRate: rate})
		if kept := len(turns) - cut; kept != want {
			t.Errorf("at a rate of %v the tail keeps %d Turns, want %d", rate, kept, want)
		}
	}
}

const countedTokenRate = 2

// compactCountedStretch closes a Segment after measuring two provider counts.
func compactCountedStretch(t *testing.T, f *fixture) compaction.Result {
	t.Helper()
	for i, reply := range countedTurns(2, countedTokenRate*400) {
		reply.StopReason = models.StopReasonEndTurn
		f.commit(reply, 501+i)
	}
	result := mustCompact(t, f.rec, compaction.Compactor{SegmentBudgetTokens: 1 << 30}, compaction.CompactConfig{KeepMessages: 1})
	if !result.Replaced || result.Compaction == nil {
		t.Fatalf("compaction did not close a Segment: %+v", result)
	}
	return result
}

func TestCheckpointKeepsTheMeasuredTokenRate(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	result := compactCountedStretch(t, f)
	if got := result.Compaction.TokenRate; got != countedTokenRate {
		t.Fatalf("compaction rate = %v, want %v", got, countedTokenRate)
	}
	if err := f.writer.Flush(f.ctx); err != nil {
		t.Fatal(err)
	}
	for name, load := range map[string]func(context.Context, store.Records, string) (*record.Record, error){
		"Open": store.Open,
		"View": store.View,
	} {
		t.Run(name, func(t *testing.T) {
			reloaded, err := load(f.ctx, f.store, f.rec.ID())
			if err != nil {
				t.Fatal(err)
			}
			if history := reloaded.Compactions(); len(history) != 1 || history[0].TokenRate != countedTokenRate {
				t.Fatalf("checkpoint history = %+v, want one compaction with rate %v", history, countedTokenRate)
			}
			if tail := reloaded.Tail(); len(tail) != 1 || tail[0].Usage != (models.Usage{}) {
				t.Fatalf("checkpoint tail = %+v, want one reply with cleared usage", tail)
			}
		})
	}
	var cutRate float64
	cut := cutFunc(func(_ []models.Message, info compaction.CutInfo) int {
		cutRate = info.TokenRate
		return 1
	})
	carried := mustCompact(t, f.rec, compaction.Compactor{Cut: cut}, compaction.CompactConfig{})
	if !carried.Replaced || carried.Compaction.TokenRate != countedTokenRate || cutRate != countedTokenRate {
		t.Fatalf("next compaction = %+v, cutter rate = %v, want rate %v in both", carried.Compaction, cutRate, countedTokenRate)
	}
}
