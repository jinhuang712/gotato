package timeline_test

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// sizes are the numbers of a State that a person compares with a window.
type sizes struct{ total, tools, part, segment int }

func sizesOf(s *timeline.State) sizes {
	c, held := s.Context(), s.Contents()
	out := sizes{total: c.TotalTokens, tools: c.ToolDefsTokens}
	if len(held.Parts) > 0 {
		out.part = held.Parts[0].Tokens
	}
	if len(held.Segments) > 0 {
		out.segment = held.Segments[0].Tokens
	}
	return out
}

// The Context is in the tokens its model's window is stated in, the
// provider's. Until the provider counts a request it is an estimate; from the
// reply on it is the count, and what comes next is sized at the rate of that
// count, through a compaction too, until the next one.
func TestTheContextIsInTheProvidersTokens(t *testing.T) {
	q := newSeq()
	built := func(tools, segment, history int) core.Event {
		return core.ContextBuilt{Header: q.stored(), Parts: []core.ContextPart{
			{Kind: core.ContextPartKindTools, Name: "read", Tokens: tools},
			{Kind: core.ContextPartKindSegment, Name: "1", Tokens: segment},
			{Kind: core.ContextPartKindReply, Tokens: history},
		}}
	}
	replied := func(input uint64) core.Event {
		reply := replyMsg("a1", "Hi", "")
		reply.Usage = models.Usage{InputTokens: input}
		return core.ReplyEnded{Header: q.stored(), Message: reply}
	}
	s := timeline.New()
	for _, step := range []struct {
		name  string
		event core.Event
		want  sizes
	}{
		{"a Segment before any count", core.SegmentClosed{Header: q.stored(), Segment: core.Segment{Number: 1, Messages: []models.Message{models.UserMessage("12345678")}}}, sizes{}},
		{"its compaction", core.CompactionEnded{Header: q.stored(), Segments: []int{1}, Compaction: &core.Compaction{Segment: 1}}, sizes{segment: 2}},
		{"a request before any count", built(200, 100, 700), sizes{1000, 200, 200, 100}},
		{"its reply", replied(1841), sizes{1841, 368, 368, 184}},
		{"a Turn stopped before a count", core.TurnEnded{Header: q.stored()}, sizes{1841, 368, 368, 184}},
		{"the next request", built(200, 100, 1700), sizes{3682, 368, 368, 184}},
		{"a reply that broke off", core.ReplyCutOff{Header: q.stored(), Message: models.Message{Usage: models.Usage{InputTokens: 4000}}}, sizes{4000, 400, 400, 200}},
		{"a compaction", core.CompactionEnded{Header: q.stored(), Segments: []int{1}, Compaction: &core.Compaction{Segment: 1}}, sizes{4000, 400, 400, 200}},
		{"the request after it", built(200, 150, 50), sizes{800, 400, 400, 300}},
		{"an interrupted Turn", core.TurnEnded{Header: q.stored(), Usage: models.Usage{InputTokens: 4000}}, sizes{4000, 2000, 2000, 1500}},
		{"a large request after one that was mostly the provider's own", built(200, 100, 9700), sizes{40_000, 800, 800, 400}},
	} {
		s.Apply(step.event)
		if got := sizesOf(s); got != step.want {
			t.Errorf("after %s the sizes are %+v, want %+v", step.name, got, step.want)
		}
	}
}

// A count that says the same rate leaves the contents the same value, which
// tells a view that nothing changed.
func TestACountAtTheSameRateChangesNoContents(t *testing.T) {
	q := newSeq()
	used := models.Usage{InputTokens: 2850}
	reply := replyMsg("a1", "Hi", "")
	reply.Usage = used
	s := fold([]core.Event{core.ContextBuilt{Header: q.stored(), Parts: parts}, core.ReplyEnded{Header: q.stored(), Message: reply}})
	held := s.Contents()
	s.Apply(core.TurnEnded{Header: q.stored(), Usage: used})
	if s.Contents() != held || held.Rate != 2 || held.Rate.Tokens(150) != 300 {
		t.Errorf("the contents went from %+v to %+v, want the same at a rate of 2", held, s.Contents())
	}
}
