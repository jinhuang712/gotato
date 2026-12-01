package timeline_test

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/apps/desktop/timeline"
	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/models"
)

func storedOnly(events []gotato.Event) []gotato.Event {
	var out []gotato.Event
	for _, e := range events {
		if e.Class() == gotato.EventClassStored {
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
	events = append(events, gotato.RunStarted{Header: q.stored()})
	events = append(events, gotato.ReplyEnded{Header: q.stored(), Message: replyMsg("a2", "", "", call(t, "c1", contract.ToolRead, contract.ReadArgs{Path: "x"}))})
	events = append(events, toolRun(q, "c1", contract.ToolRead, models.ToolResultStatusOK, "x", nil)...)
	live := fold(events)
	before := snapshot(live)

	for _, e := range storedOnly(events) {
		if live.Apply(e) {
			t.Fatalf("replayed %s reported a change", e.Kind())
		}
	}
	if !slices.EqualFunc(before, snapshot(live), itemEqual) {
		t.Fatalf("replay changed the state")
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
	events := []gotato.Event{
		gotato.RunStarted{Header: q.stored()},
		gotato.TurnStarted{Header: q.stored()},
		gotato.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		gotato.ReasoningDelta{Header: q.delta(), MessageID: "a1", Text: "hmm"},
		gotato.TextDelta{Header: q.delta(), MessageID: "a1", Text: "one "},
		gotato.ReplyPartKept{Header: q.stored(), MessageID: "a1", Text: "one ", Reasoning: "hmm"},
		gotato.TextDelta{Header: q.delta(), MessageID: "a1", Text: "two "},
		gotato.ReplyPartKept{Header: q.stored(), MessageID: "a1", Text: "two "},
		gotato.TextDelta{Header: q.delta(), MessageID: "a1", Text: "three"},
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
	re.Apply(gotato.TextDelta{Header: q.delta(), MessageID: "a1", Text: "four"})
	end := gotato.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "one two three four", "hmm")}
	re.Apply(end)
	live.Apply(gotato.TextDelta{Header: q.delta(), MessageID: "a1", Text: " four"})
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
	s := fold([]gotato.Event{
		gotato.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		gotato.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "", "only thinking")},
	})
	wantKinds(t, s, timeline.ItemThinking)
	if s.Items()[0].Elapsed != tick {
		t.Fatalf("elapsed = %v, want %v", s.Items()[0].Elapsed, tick)
	}
}

func TestActivity(t *testing.T) {
	q := newSeq()
	s := timeline.New()
	step := func(e gotato.Event, want timeline.Activity) {
		t.Helper()
		s.Apply(e)
		if got := s.Run().Activity; got != want {
			t.Fatalf("after %s activity = %s, want %s", e.Kind(), got, want)
		}
	}
	c := call(t, "c1", contract.ToolBash, contract.BashArgs{Command: "ls"})
	step(gotato.SessionClaimed{Header: q.stored()}, timeline.ActivityIdle)
	step(gotato.RunStarted{Header: q.stored()}, timeline.ActivityWaitingModel)
	step(gotato.CompactionStarted{Header: q.stored()}, timeline.ActivityCompacting)
	step(gotato.CompactionFailed{Header: q.stored()}, timeline.ActivityWaitingModel)
	step(gotato.CompactionStarted{Header: q.stored()}, timeline.ActivityCompacting)
	step(gotato.CompactionEnded{Header: q.stored()}, timeline.ActivityWaitingModel)
	step(gotato.TurnStarted{Header: q.stored()}, timeline.ActivityWaitingModel)
	step(gotato.ReplyStarted{Header: q.stored(), MessageID: "a1"}, timeline.ActivityWaitingModel)
	step(gotato.TextDelta{Header: q.delta(), MessageID: "a1", Text: "x"}, timeline.ActivityStreamingReply)
	step(gotato.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "x", "", c)}, timeline.ActivityWaitingModel)
	step(gotato.ToolStarted{Header: q.stored(), CallID: "c1"}, timeline.ActivityRunningTool)
	step(gotato.ToolEnded{Header: q.stored(), CallID: "c1", Status: models.ToolResultStatusOK}, timeline.ActivityWaitingModel)
	step(gotato.RunEnded{Header: q.stored(), Status: gotato.RunStatusCompleted}, timeline.ActivityIdle)
	if timeline.ActivityWaitingSubagents == "" {
		t.Fatal("waiting_subagents constant missing")
	}
}
