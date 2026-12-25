package timeline_test

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

func storedOnly(events []core.Event) []core.Event {
	var out []core.Event
	for _, e := range events {
		if e.Class() == core.EventClassStored {
			out = append(out, e)
		}
	}
	return out
}

func snapshot(s *timeline.State) []timeline.Item {
	out := make([]timeline.Item, len(s.Items()))
	for i, it := range s.Items() {
		out[i] = *it
		out[i].Tool = nil
	}
	return out
}

func TestReplayIsHarmless(t *testing.T) {
	q := newSeq()
	events := plainRun(q)
	read := call(t, "c1", contract.ToolRead, contract.ReadArgs{Path: "x"})
	events = append(events,
		core.RunStarted{Header: q.stored()},
		core.ReplyEnded{Header: q.stored(), Message: replyMsg("a2", "", "", read)})
	events = append(events, q.toolRun("c1", contract.ToolRead, models.ToolResultStatusOK, "x", nil)...)
	live := fold(events)
	before := snapshot(live)

	for _, e := range storedOnly(events) {
		live.Apply(e)
	}
	if !slices.EqualFunc(before, snapshot(live), itemEqual) {
		t.Fatal("replay changed the state")
	}

	fresh := fold(storedOnly(events))
	if !slices.Equal(ids(live.Items()), ids(fresh.Items())) {
		t.Fatalf("reattach IDs = %v, live %v", ids(fresh.Items()), ids(live.Items()))
	}
	if !slices.EqualFunc(before, snapshot(fresh), itemEqual) {
		t.Fatalf("reattach items differ:\n%+v\n%+v", snapshot(fresh), before)
	}
	if fresh.Head() != live.Head() {
		t.Fatalf("Head %d vs %d", fresh.Head(), live.Head())
	}
}

func itemEqual(a, b timeline.Item) bool {
	return a.ID == b.ID && a.Kind == b.Kind && a.Text == b.Text && a.Streaming == b.Streaming && a.CutOff == b.CutOff && a.At.Equal(b.At)
}

func TestReattachMidReply(t *testing.T) {
	q := newSeq()
	events := []core.Event{
		core.RunStarted{Header: q.stored()},
		core.TurnStarted{Header: q.stored()},
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.ReasoningDelta{Header: q.delta(), MessageID: "a1", Text: "hmm"},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "one "},
		core.ReplyPartKept{Header: q.stored(), MessageID: "a1", Text: "one ", Reasoning: "hmm"},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "two "},
		core.ReplyPartKept{Header: q.stored(), MessageID: "a1", Text: "two "},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "three"},
	}
	live := fold(events)
	if live.Items()[1].Text != "one two three" {
		t.Fatalf("live reply = %q", live.Items()[1].Text)
	}

	// A Client that reattaches now replays the stored Events only.
	re := fold(storedOnly(events))
	wantKinds(t, re, timeline.ItemThinking, timeline.ItemReply)
	if re.Items()[0].Text != "hmm" || re.Items()[1].Text != "one two " || !re.Items()[1].Streaming {
		t.Fatalf("restored = %q / %q streaming %v", re.Items()[0].Text, re.Items()[1].Text, re.Items()[1].Streaming)
	}
	if re.Run().Activity != timeline.ActivityStreamingReply {
		t.Fatalf("activity = %s", re.Run().Activity)
	}
	// It goes on with live deltas, then the reply's end makes it whole.
	re.Apply(core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "four"})
	end := core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "one two three four", "hmm")}
	re.Apply(end)
	live.Apply(core.TextDelta{Header: q.delta(), MessageID: "a1", Text: " four"})
	live.Apply(end)
	if !slices.EqualFunc(snapshot(re), snapshot(live), itemEqual) {
		t.Fatalf("after end:\n%+v\n%+v", snapshot(re), snapshot(live))
	}
	if re.Items()[1].Text != "one two three four" || re.Items()[1].Streaming {
		t.Fatalf("final = %+v", re.Items()[1])
	}
}

func TestReplyEndedWithoutDeltasMakesItems(t *testing.T) {
	q := newSeq()
	s := fold([]core.Event{
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "only thinking")},
	})
	wantKinds(t, s, timeline.ItemThinking)
	if s.Items()[0].Elapsed != tick {
		t.Fatalf("elapsed = %v, want %v", s.Items()[0].Elapsed, tick)
	}
}

func TestActivity(t *testing.T) {
	q := newSeq()
	s := timeline.New()
	step := func(e core.Event, want timeline.Activity) {
		t.Helper()
		s.Apply(e)
		if got := s.Run().Activity; got != want {
			t.Fatalf("after %s activity = %s, want %s", e.Kind(), got, want)
		}
	}
	c := call(t, "c1", contract.ToolBash, contract.BashArgs{Command: "ls"})
	step(core.SessionClaimed{Header: q.stored()}, timeline.ActivityIdle)
	step(core.RunStarted{Header: q.stored()}, timeline.ActivityWaitingModel)
	step(core.CompactionStarted{Header: q.stored()}, timeline.ActivityCompacting)
	step(core.CompactionFailed{Header: q.stored()}, timeline.ActivityWaitingModel)
	step(core.CompactionStarted{Header: q.stored()}, timeline.ActivityCompacting)
	recap := q.stored()
	recap.RunID = ""
	step(core.ModelRetried{Header: recap, Attempt: 1, WaitMS: 43_000}, timeline.ActivityCompacting)
	step(core.CompactionEnded{Header: q.stored()}, timeline.ActivityWaitingModel)
	step(core.TurnStarted{Header: q.stored()}, timeline.ActivityWaitingModel)
	step(core.ReplyStarted{Header: q.stored(), MessageID: "a0"}, timeline.ActivityWaitingModel)
	step(core.ModelRetried{Header: q.stored(), Attempt: 1, WaitMS: 43_000}, timeline.ActivityWaitingProvider)
	step(core.TextDelta{Header: q.delta(), MessageID: "a0", Text: "x"}, timeline.ActivityStreamingReply)
	step(core.ModelRetried{Header: q.stored(), Attempt: 2, WaitMS: 1000}, timeline.ActivityStreamingReply)
	step(core.ReplyCutOff{Header: q.stored(), Message: replyMsg("a0", "x", "")}, timeline.ActivityWaitingProvider)
	step(core.ReplyStarted{Header: q.stored(), MessageID: "a1"}, timeline.ActivityWaitingProvider)
	step(core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "x"}, timeline.ActivityStreamingReply)
	step(core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "x", "", c)}, timeline.ActivityWaitingModel)
	step(core.ToolStarted{Header: q.stored(), CallID: "c1"}, timeline.ActivityRunningTool)
	step(core.ToolEnded{Header: q.stored(), CallID: "c1", Status: models.ToolResultStatusOK}, timeline.ActivityWaitingModel)
	step(core.RunEnded{Header: q.stored(), Status: core.RunStatusCompleted}, timeline.ActivityIdle)
	if timeline.ActivityWaitingSubagents == "" {
		t.Fatal("waiting_subagents constant missing")
	}
}
