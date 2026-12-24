package core

import (
	"errors"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// turnSpans checks the Turns of a stream of Events: each that starts ends once,
// before the next one starts and before its Run ends, and what the Turns of a
// Run used adds up to what the Run used.
type turnSpans struct {
	t    *testing.T
	open map[models.RunID]models.TurnNumber
	used map[models.RunID]models.Usage
}

// requireTurnSpans fails the test when the Turns of events break turnSpans.
func requireTurnSpans(t *testing.T, events []Event) {
	t.Helper()
	spans := turnSpans{t: t, open: map[models.RunID]models.TurnNumber{}, used: map[models.RunID]models.Usage{}}
	for index, event := range events {
		spans.see(index, event)
	}
}

func (s turnSpans) see(index int, event Event) {
	s.t.Helper()
	head := event.Head()
	switch e := event.(type) {
	case TurnStarted:
		if open := s.open[head.RunID]; open != 0 {
			s.t.Errorf("event %d: Turn %d starts while Turn %d is open", index, head.Turn, open)
		}
		s.open[head.RunID] = head.Turn
	case TurnEnded:
		if open := s.open[head.RunID]; open != head.Turn {
			s.t.Errorf("event %d: Turn %d ends while Turn %d is open", index, head.Turn, open)
		}
		s.open[head.RunID], s.used[head.RunID] = 0, s.used[head.RunID].Add(e.Usage)
	case RunEnded:
		if open := s.open[head.RunID]; open != 0 {
			s.t.Errorf("event %d: the Run ends while its Turn %d is open", index, open)
		}
		if used := s.used[head.RunID]; used != e.Usage {
			s.t.Errorf("event %d: the Turns used %+v and their Run %+v", index, used, e.Usage)
		}
	}
}

// lastTurn returns the end of the last Turn of events, which must stand right
// before the end of its Run.
func lastTurn(t *testing.T, events []Event) TurnEnded {
	t.Helper()
	if len(events) < 2 || events[len(events)-1].Kind() != EventKindRunEnded {
		t.Fatalf("the events %v do not end with run_ended", kindsOf(events))
	}
	ended, ok := events[len(events)-2].(TurnEnded)
	if !ok {
		t.Fatalf("the events %v hold no turn_ended before run_ended", kindsOf(events))
	}
	return ended
}

// A Turn whose reply never comes ends all the same: as cut off, with what its
// request used, which is what the Run used.
func TestATurnWithNoReplyEnds(t *testing.T) {
	t.Parallel()
	used := models.Usage{InputTokens: 100, OutputTokens: 7}
	for _, tc := range []struct {
		name  string
		model models.Model
		used  models.Usage
	}{
		{name: "it broke while it was thinking", used: used, model: &breakingModel{first: &breakingStream{
			events: []models.ModelEvent{{Kind: models.ModelEventKindReasoningDelta, Text: "hm"}, {Kind: models.ModelEventKindUsage, Usage: used}},
			err:    errors.New("connection reset"),
		}}},
		{name: "the request was refused", model: &recordingModel{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			session := newNoticeSession(t, tc.model)
			recorder := recordAll(t, session)
			if _, err := session.Prompt(t.Context(), models.UserMessage("go")); err == nil {
				t.Fatal("the Run did not fail")
			}
			ended := lastTurn(t, recorder.events())
			if ended.StopReason != models.StopReasonCutOff || ended.Usage != tc.used || ended.Turn != 1 {
				t.Fatalf("turn_ended = %+v, want Turn 1 cut off with the usage %+v", ended, tc.used)
			}
		})
	}
}

// A Turn whose Run stops while its Tools work ends after their closing results,
// and says how each call ended.
func TestATurnStoppedInItsToolsEnds(t *testing.T) {
	t.Parallel()
	started := make(chan struct{}, 2)
	model := &recordingModel{scripts: [][]models.ModelEvent{callsScript("slow", "slow")}}
	session := newNoticeSession(t, model, WithTools(endingTool{started: started}))
	recorder := recordAll(t, session)
	cancelOnceStarted(t, session, started, 1)
	ended := lastTurn(t, recorder.events())
	if ended.StopReason != models.StopReasonToolCalls || ended.ToolCalls != 2 || len(ended.Tools) != 2 {
		t.Fatalf("turn_ended = %+v, want tool_calls with both calls", ended)
	}
	for _, tool := range ended.Tools {
		if tool.Status != models.ToolResultStatusCanceled {
			t.Errorf("the call %s ended as %s, want canceled", tool.CallID, tool.Status)
		}
	}
}

// A Turn whose result an Extension fails on ends with the closing result the
// call got in its place.
func TestATurnWhoseExtensionFailsEnds(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{callsScript("echo")}}
	session := newNoticeSession(t, model, WithTools(hookTool{id: "echo"}), WithExtension(failingPost{}))
	recorder := recordAll(t, session)
	if _, err := session.Prompt(t.Context(), models.UserMessage("go")); !models.IsCode(err, models.CodeExtensionFailure) {
		t.Fatalf("the Run ended with %v, want extension_failure", err)
	}
	ended := lastTurn(t, recorder.events())
	if len(ended.Tools) != 1 || ended.Tools[0].Status != models.ToolResultStatusFailed || !ended.Tools[0].Executed {
		t.Fatalf("turn_ended = %+v, want one call that ran and failed", ended)
	}
}
