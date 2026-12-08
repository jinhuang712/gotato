package softceiling

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

const (
	testAgent = "gotato.agent"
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
}

func newScript(created time.Time) *script {
	return &script{at: created, prompt: 6000, events: []core.Event{
		core.SessionCreated{Time: created, CreatedAt: created, Metadata: map[string]string{testAgent: testModel}},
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
		core.ContextBuilt{Header: head, Parts: []core.ContextPart{{Kind: core.ContextPartKindTools, Tokens: 6000}}},
		core.ReplyEnded{Header: head, Message: models.Message{ToolCalls: []models.ToolCall{{ID: id, ToolID: contract.ToolRead, Arguments: args}}}},
		core.ToolResultCommitted{Header: head, Message: models.Message{ToolResult: &models.ToolResult{CallID: id, Content: []models.ContentPart{{Text: strings.Repeat("x", result*bytesPerToken)}}}}},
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

// read reads Sessions of Events.
func read(sessions ...[]core.Event) []History {
	var out []History
	for _, events := range sessions {
		out = append(out, Read(events, testAgent, func(agent string) string { return agent }))
	}
	return out
}

// Once enough compactions say what one costs, the size at which the work costs
// least is suggested, rounded, with what it saves and how often it compacts.
func TestTheCheapestSizeIsSuggested(t *testing.T) {
	var sessions [][]core.Event
	for s := range 6 {
		sessions = append(sessions, longSession(4, func(i int) int { return 18_000 + 1000*((s+i)%5) }))
	}
	histories := read(sessions...)
	again := Measure(histories)
	if again.Compactions != 24 || again.mean < 19_000 || again.mean > 21_000 {
		t.Fatalf("reread = %+v, want about 20K on 24 compactions", again)
	}
	got := Suggest(histories, again, opus)
	if got == nil || got.Tokens%roundTokens != 0 || got.Tokens >= 400_000 || got.Tokens < 100_000 || got.Saves < leastSaving || got.Compactions <= got.CompactionsNow {
		t.Fatalf("suggested %+v, want a smaller multiple of 50K that saves and compacts more often", got)
	}
	now := opus
	now.SoftCeilingTokens = got.Tokens
	if again := Suggest(histories, again, now); again != nil {
		t.Errorf("the size in force is suggested again: %+v", again)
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
		histories := read(events...)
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
	w := workOn(read(longSession(4, func(int) int { return 20_000 })), haiku)
	if best := w.best(20_000); best < 2*(6000+tailTokens+20_000) {
		t.Errorf("best = %.0f, less than twice what a compaction leaves", best)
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
	s.events[0] = core.SessionCreated{CreatedAt: forked, Metadata: map[string]string{testAgent: testModel}}
	s.at = forked
	s.request(1000, "f3.go", 100)
	h := read(s.events)[0]
	if len(h.requests) != 1 || !h.requests[0].apart || h.requests[0].again != 100 {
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
