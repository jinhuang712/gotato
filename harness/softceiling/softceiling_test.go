package softceiling

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

const (
	testModel = "anthropic/claude-opus-5-5"
)

// opus is a model priced alike at every size, as the runtime runs it.
var opus = Model{
	ID: testModel, Rates: contract.Rates{Input: 4, CacheRead: 0.2, CacheWrite: 8, Output: 20},
	Retention: time.Hour, CeilingTokens: 900_000, SoftCeilingTokens: 400_000,
}

// script writes the Events of one Session.
type script struct {
	events []core.Event
	at     time.Time
	prompt uint64
	calls  int
	// rate is how many tokens the provider counts for one estimated token, 1
	// when it is not set.
	rate float64
	// front is the instruction and the tools, as counted.
	front int
}

// estimated is what the runtime estimates counted tokens at.
func (s *script) estimated(counted int) int { return int(float64(counted) / cmp.Or(s.rate, 1)) }

func newScript(created time.Time) *script {
	return &script{at: created, prompt: 6000, front: 6000, events: []core.Event{
		core.SessionCreated{Time: created, CreatedAt: created, Metadata: map[string]string{contract.SessionAgent: contract.ProfileName(testModel, "high")}},
	}}
}

// request adds one request that adds step tokens, reads the file name, and
// gets a Tool Result of result tokens.
func (s *script) request(step uint64, name string, result int) {
	s.at = s.at.Add(time.Minute)
	s.prompt += step
	s.calls++
	head, id := core.Header{Time: s.at}, models.ToolCallID(fmt.Sprint("c", s.calls))
	args, _ := json.Marshal(contract.ReadArgs{Path: "/w/" + name})
	s.events = append(s.events,
		core.TurnStarted{Header: head},
		core.ContextBuilt{Header: head, Parts: []core.ContextPart{
			{Kind: core.ContextPartKindTools, Tokens: s.estimated(s.front)}, {Kind: core.ContextPartKindReply, Tokens: s.estimated(int(s.prompt) - s.front)},
		}},
		core.ReplyEnded{Header: head, Message: models.Message{ToolCalls: []models.ToolCall{{ID: id, ToolID: contract.ToolRead, Arguments: args}}}},
		core.ToolResultCommitted{Header: head, Message: models.Message{
			Role:       models.RoleToolResult,
			Parts:      []models.ContentPart{{Kind: models.ContentKindText, Text: strings.Repeat("x", s.estimated(result)*contract.BytesPerToken)}},
			ToolResult: &models.ToolResult{CallID: id},
		}},
		core.TurnEnded{Header: head, Usage: models.Usage{InputTokens: s.prompt, OutputTokens: 800}})
}

// run starts a Run.
func (s *script) run() {
	s.events = append(s.events, core.RunStarted{Time: s.at})
}

// compact compacts the Session down to left tokens.
func (s *script) compact(left uint64) {
	s.prompt = left
	s.events = append(s.events, core.CompactionEnded{Time: s.at, Compaction: &core.Compaction{Segment: 1}})
}

// longSession is a Session of compactions, each followed by requests that read
// again tokens in all, and then by new work up to 400K.
func longSession(compactions int, again func(i int) int) []core.Event {
	s := newScript(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
	for i := range compactions + 1 {
		if i > 0 {
			s.compact(60_000)
		}
		for n := 0; s.prompt < 400_000; n++ {
			if n%8 == 0 {
				s.run()
			}
			name, result := fmt.Sprintf("new%d-%d.go", i, n), 2500
			if i > 0 && n == 0 {
				name, result = "new0-0.go", again(i)
			}
			s.request(2500, name, result)
		}
	}
	return s.events
}

// readAll reads Sessions of Events.
func readAll(sessions ...[]core.Event) []History {
	var out []History
	for _, events := range sessions {
		out = append(out, Read(events, func(model string) string { return model }))
	}
	return out
}

// A Turn whose request was sent again used what both replies did, and the size
// of its request is that of one.
func TestARequestSentAgainHasTheSizeOfOne(t *testing.T) {
	s := newScript(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
	s.request(1000, "a.go", 100)
	last := len(s.events) - 1
	one := models.Usage{InputTokens: s.prompt, OutputTokens: 800}
	s.events[last] = core.TurnEnded{Time: s.at, Usage: one.Add(one)}
	s.events = slices.Insert(s.events, 3, core.Event(core.ModelRetried{Time: s.at, Attempt: 1}))
	reply, _ := s.events[4].(core.ReplyEnded)
	reply.Message.Usage = one
	s.events[4] = reply
	got := readAll(s.events)[0].requests
	if len(got) != 1 || got[0].prompt != 7000 || got[0].out != 800 || got[0].front != 6000 {
		t.Errorf("the requests are %+v, want one of 7000 tokens with a front of 6000", got)
	}
}

// Once enough compactions say what one costs, a size is suggested that costs
// less than the one in force and compacts less than the cheapest, rounded, with
// what it changes.
func TestABalancedSizeIsSuggested(t *testing.T) {
	var sessions [][]core.Event
	for s := range 6 {
		sessions = append(sessions, longSession(4, func(i int) int { return 3000 + 1000*((s+i)%5) }))
	}
	histories := readAll(sessions...)
	again := Measure(histories)
	if again.Compactions != 24 || again.mean < 4000 || again.mean > 6000 {
		t.Fatalf("reread = %+v, want about 5K on 24 compactions", again)
	}
	got := Suggest(histories, again, opus)
	if got == nil || got.Tokens%roundTokens != 0 || got.Tokens >= 400_000 || got.CostLess < leastSaving || got.TimeMore <= 0 || got.CompactionsMore <= got.TimeMore {
		t.Fatalf("suggested %+v, want a smaller multiple of 50K that saves, and compacts more often", got)
	}
	w := workOn(histories, opus)
	cheapest := slices.MinFunc(w.curve(again.mean), func(a, b point) int { return cmp.Compare(a.dollars, b.dollars) })
	if float64(got.Tokens) <= cheapest.size {
		t.Errorf("suggested %d, want more than the cheapest size %.0f, which compacts more", got.Tokens, cheapest.size)
	}
	other := opus
	other.ID = "anthropic/claude-fable-5-2"
	if got := Suggest(histories, again, other); got != nil {
		t.Errorf("a model with no work is suggested %+v", got)
	}
}

// Nothing is suggested while the compactions do not say enough: too few, all of
// one Session, or too different from one another.
func TestNothingIsSuggestedUntilItIsSure(t *testing.T) {
	alike := func(int) int { return 20_000 }
	sessions := func(n, compactions int, again func(int) int) (out [][]core.Event) {
		for range n {
			out = append(out, longSession(compactions, again))
		}
		return out
	}
	for name, events := range map[string][][]core.Event{
		"none":                      nil,
		"too few":                   sessions(6, 3, alike),
		"one Session":               sessions(1, 24, alike),
		"far apart from each other": sessions(6, 4, func(i int) int { return 150_000 * (i % 2) }),
	} {
		histories := readAll(events...)
		if got := Suggest(histories, Measure(histories), opus); got != nil {
			t.Errorf("%s: suggested %+v", name, got)
		}
	}
}

// A price tier makes a small size cheap, but no size is suggested that what a
// compaction leaves would pass by itself.
func TestASizeHoldsWhatACompactionLeaves(t *testing.T) {
	haiku := Model{ID: testModel, Retention: time.Hour, CeilingTokens: 900_000, SoftCeilingTokens: 100_000, Rates: contract.Rates{
		Input: 0.1, CacheRead: 0.01, CacheWrite: 0.2, Output: 0.5,
		Tiers: []contract.RateTier{{AboveTokens: 100_000, Input: 0.5, CacheRead: 0.05, CacheWrite: 1, Output: 2.5}},
	}}
	w := workOn(readAll(longSession(4, func(int) int { return 20_000 })), haiku)
	best := w.balance(20_000)
	if left := 6000 + mergePast(best) + tailTokens + 20_000; best <= left {
		t.Errorf("best = %.0f, and a compaction leaves up to %.0f", best, left)
	}
}

// The instruction, the tools and what is read again are sized as the provider
// counts them, like the requests they are taken from: a model whose tokens hold
// half the bytes has the same work, at the same sizes. What is the front of one
// model is not that of another.
func TestTheWorkIsInTheProvidersTokens(t *testing.T) {
	work := func(rate float64) *script {
		s := newScript(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
		s.rate = rate
		s.request(1000, "a.go", 100)
		s.request(1000, "a.go", 300)
		return s
	}
	for _, rate := range []float64{1, 2} {
		h := readAll(work(rate).events)[0]
		if w := workOn([]History{h}, opus); w.front != 6000 || h.requests[1].again != 300 {
			t.Errorf("at %v tokens for an estimated one the front is %.0f and %.0f are read again, want 6000 and 300", rate, w.front, h.requests[1].again)
		}
	}
	s := work(1)
	s.events = append(s.events, core.MetadataChanged{Key: contract.SessionAgent, Value: contract.ProfileName("p/other", "high")})
	s.front = 20_000
	s.prompt = 90_000
	s.request(1000, "b.go", 100)
	if w := workOn(readAll(s.events), opus); w.front != 6000 {
		t.Errorf("the front is %.0f after a request to another model, want 6000", w.front)
	}
}

// A fork holds a copy of the Events of the Session it was made from, which
// count once, with that Session; what the copy read is known to the fork.
func TestAForkCountsItsOwnRequestsAlone(t *testing.T) {
	s := newScript(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
	for i := range 30 {
		s.request(1000, fmt.Sprintf("f%d.go", i), 100)
	}
	forked := s.at.Add(time.Second)
	s.events[0] = core.SessionCreated{CreatedAt: forked, Metadata: map[string]string{contract.SessionAgent: contract.ProfileName(testModel, "high")}}
	s.at = forked
	s.request(1000, "f3.go", 100)
	h := readAll(s.events)[0]
	if len(h.requests) != 1 || !h.requests[0].startsAnew || h.requests[0].again != 100 {
		t.Errorf("requests of the fork = %+v", h.requests)
	}
}

// What a call names says whether its result was read before: a file under any
// spelling of its path, a page, and what a compaction moved out.
func TestWhatACallReadsAgain(t *testing.T) {
	call := func(tool, args string) models.ToolCall {
		return models.ToolCall{ID: "c", ToolID: tool, Arguments: json.RawMessage(args)}
	}
	for _, c := range []struct {
		before, now models.ToolCall
		want        float64
	}{
		{call(contract.ToolRead, `{"path":"/w/a/b.go"}`), call(contract.ToolBash, `{"command":"sed -n 1,5p a/b.go"}`), 1},
		{call(contract.ToolWrite, `{"path":"b.go"}`), call(contract.ToolBash, `{"command":"cat b.go c.go"}`), 0.5},
		{call(contract.ToolRead, `{"path":"a.go"}`), call(contract.ToolRead, `{"path":"b.go"}`), 0},
		{call(contract.ToolBash, `{"command":"go test ./..."}`), call(contract.ToolBash, `{"command":"go test ./..."}`), 0},
		{call(contract.ToolWebFetch, `{"url":"https://go.dev/doc"}`), call(contract.ToolWebFetch, `{"url":"https://go.dev/doc"}`), 1},
		{call(contract.ToolBash, `{"command":"ls"}`), call(ref.ReadSegment, `{"segment":1}`), 1},
	} {
		r := reader{calls: map[models.ToolCallID]float64{}, known: map[string]bool{}}
		r.called([]models.ToolCall{c.before})
		delete(r.calls, "c")
		r.called([]models.ToolCall{c.now})
		if got := r.calls["c"]; got != c.want {
			t.Errorf("%s after %s: %v read again, want %v", c.now.Arguments, c.before.Arguments, got, c.want)
		}
	}
}
