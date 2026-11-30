package timeline_test

import (
	"math"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/apps/desktop/timeline"
	"github.com/jinhuang712/gotato/gotato"
)

// The usage of the two Turns of usageRun.
var (
	firstUsage  = gotato.Usage{InputTokens: 1000, CacheWriteTokens: 800, OutputTokens: 50, TotalTokens: 1050}
	secondUsage = gotato.Usage{InputTokens: 1200, CacheReadTokens: 800, CacheWriteTokens: 300, OutputTokens: 80, TotalTokens: 1280}
)

// usageRun is one Run of two Turns. The first answers with a delta one tick
// after its reply started, the second with a kept part two ticks after (a retry between).
func usageRun(q *seq) []gotato.Event {
	turn := func(n gotato.TurnNumber, h gotato.Header) gotato.Header { h.Turn = n; return h }
	return []gotato.Event{
		gotato.RunStarted{Header: q.stored()},
		gotato.TurnStarted{Header: turn(1, q.stored())},
		gotato.ContextBuilt{Header: turn(1, q.stored()), PrefixHash: "p1"},
		gotato.ReplyStarted{Header: turn(1, q.stored()), MessageID: "a1"},
		gotato.TextDelta{Header: turn(1, q.delta()), MessageID: "a1", Text: "Hel"},
		gotato.TextDelta{Header: turn(1, q.delta()), MessageID: "a1", Text: "lo"},
		gotato.ReplyEnded{Header: turn(1, q.stored()), Model: "model-a", Message: replyMsg("a1", "Hello", "")},
		gotato.TurnEnded{Header: turn(1, q.stored()), Usage: firstUsage, ElapsedMS: 4000},
		gotato.TurnStarted{Header: turn(2, q.stored())},
		gotato.ContextBuilt{Header: turn(2, q.stored()), PrefixHash: "p1"},
		gotato.ReplyStarted{Header: turn(2, q.stored()), MessageID: "a2"},
		gotato.ModelRetried{Header: turn(2, q.stored()), Attempt: 1},
		gotato.ReplyPartKept{Header: turn(2, q.stored()), MessageID: "a2", Text: "Done"},
		gotato.ReplyEnded{Header: turn(2, q.stored()), Model: "model-a", Message: replyMsg("a2", "Done", "")},
		gotato.TurnEnded{Header: turn(2, q.stored()), Usage: secondUsage, ElapsedMS: 6500},
		gotato.RunEnded{Header: q.stored(), Status: gotato.RunStatusCompleted, Turns: 2},
	}
}

func TestLedgerRowsAndTotals(t *testing.T) {
	s := fold(usageRun(newSeq()))
	turns := s.Turns()
	if len(turns) != 2 {
		t.Fatalf("turns = %+v", turns)
	}
	want := []timeline.TurnUsage{
		{Number: 1, Run: "run-1", Turn: 1, Model: "model-a", Usage: firstUsage, FirstToken: tick, Elapsed: 4 * time.Second},
		{Number: 2, Run: "run-1", Turn: 2, Model: "model-a", Usage: secondUsage, FirstToken: 2 * tick, Elapsed: 6500 * time.Millisecond},
	}
	for i := range want {
		if turns[i] != want[i] {
			t.Errorf("turn %d = %+v, want %+v", i+1, turns[i], want[i])
		}
	}
	total := timeline.Sum(turns)
	if total.InputTokens != 2200 || total.CacheReadTokens != 800 || total.CacheWriteTokens != 1100 || total.OutputTokens != 130 {
		t.Errorf("totals = %+v", total)
	}
	if rate := timeline.CacheRate(total); math.Abs(rate-800.0/2200) > 1e-9 {
		t.Errorf("cache rate = %v, want %v", rate, 800.0/2200)
	}
	if rate := timeline.CacheRate(gotato.Usage{}); rate != 0 {
		t.Errorf("cache rate of nothing = %v", rate)
	}
}

// A replay of the stored Events, which carries no delta, gives the same rows,
// with the first token of the Turn whose reply streamed in deltas unknown.
func TestLedgerReplay(t *testing.T) {
	var stored []gotato.Event
	for _, e := range usageRun(newSeq()) {
		if e.Class() == gotato.EventClassStored {
			stored = append(stored, e)
		}
	}
	s := fold(stored)
	s2 := fold(append(stored, stored...))
	turns, again := s.Turns(), s2.Turns()
	if len(turns) != 2 || len(again) != 2 || turns[1] != again[1] {
		t.Fatalf("replay turns = %+v, twice %+v", turns, again)
	}
	if turns[0].FirstToken != 0 || turns[0].Usage != firstUsage || turns[1].FirstToken != 2*tick {
		t.Errorf("replay turns = %+v", turns)
	}
}

func TestCost(t *testing.T) {
	rates := contract.Rates{Input: 3, CacheRead: 0.3, CacheWrite: 3.75, Output: 15}
	// 200 fresh input tokens at 3, 800 written at 3.75, 50 out at 15, per million.
	want := (200*3 + 800*3.75 + 50*15) / 1e6
	if got := timeline.Cost(firstUsage, rates); math.Abs(got-want) > 1e-12 {
		t.Errorf("cost = %v, want %v", got, want)
	}
	want2 := want + (100*3+800*0.3+300*3.75+80*15)/1e6
	if got := timeline.Cost(timeline.Sum(fold(usageRun(newSeq())).Turns()), rates); math.Abs(got-want2) > 1e-12 {
		t.Errorf("cost of the conversation = %v, want %v", got, want2)
	}
}

// A request is priced at the tier its prompt size falls in: the largest tier
// its prompt is larger than, else the base rates.
func TestCostUsesTheTierOfThePrompt(t *testing.T) {
	rates := contract.Rates{Input: 1, Output: 5, Tiers: []contract.RateTier{
		{AboveTokens: 200_000, Input: 4, Output: 20},
		{AboveTokens: 100_000, Input: 2, Output: 10},
	}}
	for _, c := range []struct {
		input uint64
		want  float64
	}{
		{100_000, (100_000*1 + 1000*5) / 1e6},
		{100_001, (100_001*2 + 1000*10) / 1e6},
		{300_000, (300_000*4 + 1000*20) / 1e6},
	} {
		u := gotato.Usage{InputTokens: c.input, OutputTokens: 1000}
		if got := timeline.Cost(u, rates); math.Abs(got-c.want) > 1e-12 {
			t.Errorf("cost of a %d-token prompt = %v, want %v", c.input, got, c.want)
		}
	}
}
