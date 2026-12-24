package timeline_test

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// The usage of the two Turns of usageRun.
var (
	firstUsage  = models.Usage{InputTokens: 1000, CacheWriteTokens: 800, OutputTokens: 50, TotalTokens: 1050}
	secondUsage = models.Usage{InputTokens: 1200, CacheReadTokens: 800, CacheWriteTokens: 300, OutputTokens: 80, TotalTokens: 1280}
)

// usageRun is one Run of two Turns. The first answers with a delta one tick
// after its reply started, the second with a kept part two ticks after (a retry between).
func usageRun(q *seq) []core.Event {
	turn := func(n models.TurnNumber, h core.Header) core.Header { h.Turn = n; return h }
	return []core.Event{
		core.RunStarted{Header: q.stored()},
		core.TurnStarted{Header: turn(1, q.stored())},
		core.ContextBuilt{Header: turn(1, q.stored()), PrefixHash: "p1"},
		core.ReplyStarted{Header: turn(1, q.stored()), MessageID: "a1"},
		core.TextDelta{Header: turn(1, q.delta()), MessageID: "a1", Text: "Hel"},
		core.TextDelta{Header: turn(1, q.delta()), MessageID: "a1", Text: "lo"},
		core.ReplyEnded{Header: turn(1, q.stored()), Model: "model-a", Message: replyMsg("a1", "Hello", "")},
		core.TurnEnded{Header: turn(1, q.stored()), Usage: firstUsage, ElapsedMS: 4000},
		core.TurnStarted{Header: turn(2, q.stored())},
		core.ContextBuilt{Header: turn(2, q.stored()), PrefixHash: "p1"},
		core.ReplyStarted{Header: turn(2, q.stored()), MessageID: "a2"},
		core.ModelRetried{Header: turn(2, q.stored()), Attempt: 1},
		core.ReplyPartKept{Header: turn(2, q.stored()), MessageID: "a2", Text: "Done"},
		core.ReplyEnded{Header: turn(2, q.stored()), Model: "model-a", Message: replyMsg("a2", "Done", "")},
		core.TurnEnded{Header: turn(2, q.stored()), Usage: secondUsage, ElapsedMS: 6500},
		core.RunEnded{Header: q.stored(), Status: core.RunStatusCompleted, Turns: 2},
	}
}

// at is the time of the n-th Event a new seq stamps.
func at(n int) time.Time {
	return newSeq().at.Add(time.Duration(n) * tick)
}

func TestLedgerRowsAndTotals(t *testing.T) {
	s := fold(usageRun(newSeq()))
	turns := s.Turns()
	if len(turns) != 2 {
		t.Fatalf("turns = %+v", turns)
	}
	// The second Turn's call was retried; its row keeps the start of the last call.
	want := []timeline.TurnUsage{
		{Number: 1, Run: "run-1", Turn: 1, Model: "model-a", Usage: firstUsage, FirstToken: tick, ReplyElapsed: 3 * tick, Elapsed: 4 * time.Second, StartedAt: at(4)},
		{Number: 2, Run: "run-1", Turn: 2, Model: "model-a", Usage: secondUsage, FirstToken: 2 * tick, ReplyElapsed: 3 * tick, Elapsed: 6500 * time.Millisecond, StartedAt: at(11)},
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
	if rate := timeline.CacheRate(models.Usage{}); rate != 0 {
		t.Errorf("cache rate of nothing = %v", rate)
	}
}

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

// A replay of the stored Events, which carries no delta, gives the same rows,
// with the first token of the Turn whose reply streamed in deltas unknown.
func TestLedgerReplay(t *testing.T) {
	var stored []core.Event
	for _, e := range usageRun(newSeq()) {
		if e.Class() == core.EventClassStored {
			stored = append(stored, e)
		}
	}
	s := fold(stored)
	s2 := fold(append(stored, stored...))
	turns, again := s.Turns(), s2.Turns()
	if len(turns) != 2 || len(again) != 2 || turns[1] != again[1] {
		t.Fatalf("replay turns = %+v, twice %+v", turns, again)
	}
	if turns[0].FirstToken != 0 || turns[0].Usage != firstUsage || turns[1].FirstToken != 2*tick || turns[0].StartedAt.IsZero() {
		t.Errorf("replay turns = %+v", turns)
	}
	if got := timeline.DecodeDuration(turns[0]); got != 3*tick {
		t.Errorf("decode duration without deltas = %v, want %v", got, 3*tick)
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
		u := models.Usage{InputTokens: c.input, OutputTokens: 1000}
		if got := timeline.Cost(u, rates); math.Abs(got-c.want) > 1e-12 {
			t.Errorf("cost of a %d-token prompt = %v, want %v", c.input, got, c.want)
		}
	}
}

// A reply that is only a tool call streams no delta: its first piece is the
// whole call, which comes with reply_ended, live and on a replay alike. A
// reasoning delta times the first piece too.
func TestLedgerTimesEveryKindOfFirstPiece(t *testing.T) {
	q := newSeq()
	turn := func(n models.TurnNumber, h core.Header) core.Header { h.Turn = n; return h }
	call := models.ToolCall{ID: "c1", ToolID: "read", Arguments: []byte(`{}`)}
	events := []core.Event{
		core.RunStarted{Header: q.stored()},
		core.TurnStarted{Header: turn(1, q.stored())},
		core.ReplyStarted{Header: turn(1, q.stored()), MessageID: "a1"},
		core.ReplyEnded{Header: turn(1, q.stored()), Model: "model-a", Message: replyMsg("a1", "", "", call)},
		core.TurnEnded{Header: turn(1, q.stored())},
		core.TurnStarted{Header: turn(2, q.stored())},
		core.ReplyStarted{Header: turn(2, q.stored()), MessageID: "a2"},
		core.ReasoningDelta{Header: turn(2, q.delta()), MessageID: "a2", Text: "hm"},
		core.TextDelta{Header: turn(2, q.delta()), MessageID: "a2", Text: "ok"},
		core.ReplyEnded{Header: turn(2, q.stored()), Model: "model-a", Message: replyMsg("a2", "ok", "hm")},
		core.TurnEnded{Header: turn(2, q.stored())},
	}
	turns := fold(events).Turns()
	if len(turns) != 2 || turns[0].FirstToken != tick || turns[1].FirstToken != tick {
		t.Errorf("turns = %+v, want a first token of one tick each", turns)
	}
	var stored []core.Event
	for _, e := range events {
		if e.Class() == core.EventClassStored {
			stored = append(stored, e)
		}
	}
	if replayed := fold(stored).Turns(); replayed[0].FirstToken != tick || replayed[1].FirstToken != 0 {
		t.Errorf("replayed turns = %+v, want the tool call timed and the streamed reply unknown", replayed)
	}
}

// recapUsage is what the request of a compaction used.
var recapUsage = models.Usage{InputTokens: 9000, CacheReadTokens: 8000, OutputTokens: 700, TotalTokens: 9700}

// The request of a compaction is a row with no number. One made in a Turn
// comes before the Turn's request and went to the Run's model, which the Turn
// names; one made between two Runs comes last and went to the model of the
// last Turn. The Turns keep their numbers, their times and their usage.
func TestRequestsHoldTheCompactions(t *testing.T) {
	q := newSeq()
	turn := func(n models.TurnNumber, h core.Header) core.Header { h.Turn = n; return h }
	compacted := func(running models.RunID) core.Event {
		return core.CompactionEnded{Header: q.stored(), Running: running, Compaction: &core.Compaction{RecapUsage: &recapUsage}}
	}
	events := append(usageRun(q), asks("p/model-a"), compacted(""))
	q.run = "run-2"
	// The Run keeps the model that it started with.
	events = append(events,
		asks("q/model-b"),
		core.RunStarted{Header: q.stored()},
		asks("p/model-a"),
		core.TurnStarted{Header: turn(1, q.stored())},
		compacted("run-2"),
		core.CompactionEnded{Header: q.stored(), Running: "run-2", Compaction: &core.Compaction{}},
		core.ReplyStarted{Header: turn(1, q.stored()), MessageID: "b1"},
		core.TextDelta{Header: turn(1, q.delta()), MessageID: "b1", Text: "Hi"},
		core.ReplyEnded{Header: turn(1, q.stored()), Model: "model-b", Message: replyMsg("b1", "Hi", "")},
		core.TurnEnded{Header: turn(1, q.stored()), Usage: firstUsage, ElapsedMS: 4000},
		core.RunEnded{Header: q.stored(), Status: core.RunStatusCompleted, Turns: 1},
	)
	s := fold(events)
	third := timeline.TurnUsage{
		Number: 3, Run: "run-2", Turn: 1, Asked: "q/model-b", Model: "model-b", Usage: firstUsage,
		FirstToken: tick, ReplyElapsed: 2 * tick, Elapsed: 4 * time.Second, StartedAt: at(22), Compacted: true,
	}
	want := []timeline.TurnUsage{
		{Asked: "p/model-a", Usage: recapUsage, StartedAt: at(17)},
		{Run: "run-2", Asked: "q/model-b", Usage: recapUsage, StartedAt: at(20)},
		third,
	}
	if got := s.Requests(); len(got) != 5 || !slices.Equal(got[2:], want) {
		t.Errorf("requests = %+v, want the two Turns of the first Run and %+v", got, want)
	}
	if got := s.Turns(); len(got) != 3 || got[2] != third {
		t.Errorf("turns = %+v, want 3, the last %+v", got, third)
	}
	if got := s.Context().Usage; got != firstUsage {
		t.Errorf("the last Turn used %+v, want %+v", got, firstUsage)
	}
}

// asks says that a Session goes on with the profile of a model.
func asks(model string) core.Event {
	return core.MetadataChanged{Key: contract.SessionAgent, Value: contract.ProfileName(model, "high")}
}

// TestRequestsHoldFailedCompactions covers accounting and the model asked.
func TestRequestsHoldFailedCompactions(t *testing.T) {
	q := newSeq()
	s := fold(usageRun(q))
	q.run = ""
	idle := core.CompactionFailed{Header: q.stored(), RecapUsage: &recapUsage, Cause: models.CodeCanceled}
	q.run = "run-2"
	start := core.RunStarted{Header: q.stored()}
	turn := core.TurnStarted{Header: q.stored()}
	compacting := core.CompactionStarted{Header: q.stored()}
	failed := core.CompactionFailed{Header: q.stored(), RecapUsage: &recapUsage, Cause: models.CodeStoreFailure}
	failed.RunID = "" // Session-scoped event emitted by the compactor in a Run.
	applyAll(s, []core.Event{asks("p/model-a"), idle, asks("q/model-b"), start, turn, compacting, failed})
	if s.Run().Activity != timeline.ActivityWaitingModel {
		t.Fatalf("activity after failure = %v, want waiting for the model", s.Run().Activity)
	}
	if got := s.Requests()[3].ModelID(); got != "q/model-b" {
		t.Errorf("model before the Run answers = %q, want q/model-b", got)
	}
	unpaid := core.CompactionFailed{Header: q.stored(), Cause: models.CodeCanceled}
	ended := core.CompactionEnded{Header: q.stored(), Running: q.run, Compaction: &core.Compaction{RecapUsage: &recapUsage}}
	applyAll(s, []core.Event{
		unpaid, ended,
		core.ReplyEnded{Header: q.stored(), Model: "model-b", Message: replyMsg("b1", "Done", "")},
		core.TurnEnded{Header: q.stored(), Usage: firstUsage},
		failed, // A replay adds no usage again.
	})
	requests, turns := s.Requests(), s.Turns()
	want := []timeline.TurnUsage{
		{Asked: "p/model-a", Usage: recapUsage, StartedAt: idle.Time, Failed: true, Cause: models.CodeCanceled},
		{Run: "run-2", Asked: "q/model-b", Usage: recapUsage, StartedAt: failed.Time, Failed: true, Cause: models.CodeStoreFailure},
		{Run: "run-2", Asked: "q/model-b", Usage: recapUsage, StartedAt: ended.Time},
	}
	if len(requests) != 6 || !slices.Equal(requests[2:5], want) {
		t.Fatalf("requests = %+v, want the recap rows %+v", requests, want)
	}
	wantTurn := timeline.TurnUsage{Number: 3, Run: "run-2", Asked: "q/model-b", Model: "model-b", Usage: firstUsage, Compacted: true}
	if !slices.Equal(turns, []timeline.TurnUsage{requests[0], requests[1], wantTurn}) {
		t.Fatalf("turns = %+v, want three non-recap rows", turns)
	}
	if got := timeline.Sum(requests); got != (models.Usage{InputTokens: 30200, OutputTokens: 2280, TotalTokens: 32480, CacheReadTokens: 24800, CacheWriteTokens: 1900}) {
		t.Errorf("request usage = %+v, want both failed recaps, the successful recap, and three turns", got)
	}
}

// TestReplyElapsedExcludesTools covers timing a model reply inside a longer Turn.
func TestReplyElapsedExcludesTools(t *testing.T) {
	q := newSeq()
	call := models.ToolCall{ID: "c1", ToolID: "read"}
	events := []core.Event{
		core.TurnStarted{Header: q.stored()},
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "Checking"},
		core.ReplyEnded{Header: q.stored(), Model: "model-a", Message: replyMsg("a1", "Checking", "", call)},
		core.ToolStarted{Header: q.stored(), CallID: call.ID, ToolID: call.ToolID},
	}
	q.at = q.at.Add(30 * time.Second)
	events = append(events,
		core.ToolEnded{Header: q.stored(), CallID: call.ID, ToolID: call.ToolID},
		core.TurnEnded{Header: q.stored(), Usage: models.Usage{OutputTokens: 20}, ElapsedMS: 36_000},
	)
	turn := fold(events).Turns()[0]
	if turn.ReplyElapsed != 2*time.Second || turn.Elapsed != 36*time.Second {
		t.Errorf("reply elapsed = %v and turn elapsed = %v, want 2s and 36s", turn.ReplyElapsed, turn.Elapsed)
	}
	if speed, ok := timeline.Speed(turn); !ok || speed != 20 {
		t.Errorf("speed = %v, %t, want 20 output tokens per second", speed, ok)
	}
}

// TestReplyElapsedRequiresLaterEnd covers missing and non-increasing timestamps.
func TestReplyElapsedRequiresLaterEnd(t *testing.T) {
	ended := core.Header{Time: at(2)}
	for _, started := range []time.Time{{}, at(2), at(3)} {
		start := core.Header{Time: started}
		events := []core.Event{
			core.TurnStarted{},
			core.ReplyStarted{Header: start},
			core.ReplyEnded{Header: ended},
		}
		if got := fold(events).Turns()[0].ReplyElapsed; got != 0 {
			t.Errorf("elapsed with start %v, end %v = %v, want zero", started, at(2), got)
		}
	}
}

// TestSpeed covers decode timing, fallback to reply timing and missing data.
func TestSpeed(t *testing.T) {
	for _, tc := range []struct {
		name         string
		first, reply time.Duration
		output       uint64
		duration     time.Duration
		speed        float64
	}{
		{"decode", tick, 3 * tick, 20, 2 * tick, 10},
		{"no first token", 0, 2 * tick, 20, 2 * tick, 10},
		{"first token at the end", 2 * tick, 2 * tick, 20, 2 * tick, 10},
		{"first token after the end", 3 * tick, 2 * tick, 20, 2 * tick, 10},
		{"negative first token", -tick, 2 * tick, 20, 2 * tick, 10},
		{"no reply time", tick, 0, 20, 0, 0},
		{"negative reply time", 0, -tick, 20, 0, 0},
		{"no output tokens", tick, 3 * tick, 0, 2 * tick, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turn := timeline.TurnUsage{FirstToken: tc.first, ReplyElapsed: tc.reply, Usage: models.Usage{OutputTokens: tc.output}}
			if got := timeline.DecodeDuration(turn); got != tc.duration {
				t.Errorf("decode duration = %v, want %v", got, tc.duration)
			}
			if got, ok := timeline.Speed(turn); got != tc.speed || ok != (tc.speed > 0) {
				t.Errorf("speed = %v, %t, want %v, %t", got, ok, tc.speed, tc.speed > 0)
			}
		})
	}
}

// TestAverageSpeed checks duration weighting and excludes unmeasurable requests.
func TestAverageSpeed(t *testing.T) {
	invalid := []timeline.TurnUsage{
		{ReplyElapsed: 2 * tick},
		{Usage: models.Usage{OutputTokens: 90}},
	}
	turns := append(slices.Clone(invalid),
		timeline.TurnUsage{FirstToken: tick, ReplyElapsed: 2 * tick, Usage: models.Usage{OutputTokens: 20}},
		timeline.TurnUsage{ReplyElapsed: 3 * tick, Usage: models.Usage{OutputTokens: 100}},
	)
	if got, ok := timeline.AverageSpeed(turns); got != 30 || !ok {
		t.Errorf("average speed = %v, %t, want 120 tokens over 4 seconds", got, ok)
	}
	for _, rows := range [][]timeline.TurnUsage{nil, invalid} {
		if got, ok := timeline.AverageSpeed(rows); got != 0 || ok {
			t.Errorf("average speed = %v, %t, want zero, false for %+v", got, ok, rows)
		}
	}
}

// TestLiveSpeedTracksDeltasAndResets covers live bytes, timestamps and reply boundaries.
func TestLiveSpeedTracksDeltasAndResets(t *testing.T) {
	end := core.Header{Time: at(7)}
	for _, tc := range []struct {
		event core.Event
		want  timeline.LiveSpeed
	}{
		{core.ReplyEnded{Header: end, Message: replyMsg("a1", "ok", "思")}, timeline.LiveSpeed{}},
		{core.ReplyCutOff{Header: end, Message: replyMsg("a1", "ok", "思")}, timeline.LiveSpeed{}},
		{core.CompactionStarted{Header: end}, timeline.LiveSpeed{}},
		{core.TurnStarted{Header: end}, timeline.LiveSpeed{}},
		{core.TurnEnded{Header: end}, timeline.LiveSpeed{}},
		{core.RunEnded{Header: end}, timeline.LiveSpeed{}},
		{core.ReplyStarted{Header: end, MessageID: "a2"}, timeline.LiveSpeed{Active: true}},
	} {
		t.Run(string(tc.event.Kind()), func(t *testing.T) {
			q := newSeq()
			s := timeline.New()
			step := func(e core.Event, want timeline.LiveSpeed) {
				t.Helper()
				s.Apply(e)
				if got := s.LiveSpeed(); got != want {
					t.Errorf("after %s, live speed = %+v, want %+v", e.Kind(), got, want)
				}
			}
			step(core.TurnStarted{Header: q.stored()}, timeline.LiveSpeed{})
			step(core.ReplyStarted{Header: q.stored(), MessageID: "a1"}, timeline.LiveSpeed{Active: true})
			step(core.TextDelta{Header: q.delta(), MessageID: "a1", Phase: models.TextPhaseAnswer}, timeline.LiveSpeed{Active: true})
			thinking := core.ReasoningDelta{Header: q.delta(), MessageID: "a1", Text: "思"}
			want := timeline.LiveSpeed{Active: true, FirstToken: 2 * tick, FirstAt: thinking.Time, LastAt: thinking.Time, Bytes: len(thinking.Text)}
			step(thinking, want)
			part := core.ReplyPartKept{Header: q.stored(), MessageID: "a1", Reasoning: thinking.Text}
			step(part, want)
			text := core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "ok"}
			want.LastAt, want.Bytes = text.Time, len(thinking.Text)+len(text.Text)
			step(text, want)
			step(tc.event, tc.want)
		})
	}
}

// CostBy splits the cost by kind of token and Cost is its sum, at the tier of
// the prompt; Saved is what sending every input token fresh would have cost
// more.
func TestCostBySplitsTheCost(t *testing.T) {
	rates := contract.Rates{Input: 3, CacheRead: 0.3, CacheWrite: 3.75, Output: 15, Tiers: []contract.RateTier{
		{AboveTokens: 5000, Input: 6, CacheRead: 0.6, CacheWrite: 7.5, Output: 30},
	}}
	for _, c := range []struct {
		name  string
		usage models.Usage
		split timeline.CostSplit
		saved float64
	}{
		{"base rates", firstUsage, timeline.CostSplit{Output: 50 * 15e-6, Fresh: 200 * 3e-6, Written: 800 * 3.75e-6}, 1000*3e-6 - (200*3+800*3.75)*1e-6},
		{"above a tier", models.Usage{InputTokens: 10000, CacheReadTokens: 8000, OutputTokens: 100},
			timeline.CostSplit{Output: 100 * 30e-6, Fresh: 2000 * 6e-6, Read: 8000 * 0.6e-6}, 10000*6e-6 - 2000*6e-6 - 8000*0.6e-6},
		{"nothing", models.Usage{}, timeline.CostSplit{}, 0},
	} {
		got := timeline.CostBy(c.usage, rates)
		for _, part := range [][2]float64{{got.Read, c.split.Read}, {got.Written, c.split.Written}, {got.Fresh, c.split.Fresh}, {got.Output, c.split.Output}} {
			if math.Abs(part[0]-part[1]) > 1e-12 {
				t.Errorf("%s: split = %+v, want %+v", c.name, got, c.split)
			}
		}
		if total := got.Read + got.Written + got.Fresh + got.Output; math.Abs(timeline.Cost(c.usage, rates)-total) > 1e-15 {
			t.Errorf("%s: cost = %v, want the split's total %v", c.name, timeline.Cost(c.usage, rates), total)
		}
		if saved := timeline.Saved(c.usage, rates); math.Abs(saved-c.saved) > 1e-12 {
			t.Errorf("%s: saved = %v, want %v", c.name, saved, c.saved)
		}
	}
}
