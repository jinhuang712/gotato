package core

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// A subscriber reads what each piece of a reply is as it comes: the phase the
// provider gave it, how many calls came before it, and the call the model begins
// to write, which makes the text before it commentary. A delta that only names a
// phase is sent on too.
func TestDeltasSayWhatTheReplyIs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	call := models.ToolCall{ID: "call-1", ToolID: "demo.echo", Arguments: []byte(`{"value":"x"}`)}
	model := &testModel{scripts: [][]models.ModelEvent{
		{
			{Kind: models.ModelEventKindReasoningDelta, Text: "Found it.", Phase: models.TextPhaseCommentary},
			{Kind: models.ModelEventKindToolCallOpened, ToolCall: &models.ToolCall{ID: call.ID, ToolID: call.ToolID}},
			{Kind: models.ModelEventKindToolCall, ToolCall: &call},
			{Kind: models.ModelEventKindReasoningDelta, Text: "Next."},
			{Kind: models.ModelEventKindTextDelta, Text: "It runs."},
			{Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls},
		},
		{
			{Kind: models.ModelEventKindTextDelta, Text: "Fixed."},
			{Kind: models.ModelEventKindTextDelta, Phase: models.TextPhaseAnswer},
			{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn},
		},
	}}
	s, err := NewSession(ctx, WithModel(model), WithTools(&scriptedTool{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(ctx) }()
	events := recordAll(t, s)
	result, err := s.Prompt(ctx, models.UserMessage("go"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, event := range events.events() {
		switch e := event.(type) {
		case ReasoningDelta:
			got = append(got, fmt.Sprintf("reasoning %q %s after %d", e.Text, e.Phase, e.AfterCalls))
		case TextDelta:
			got = append(got, fmt.Sprintf("text %q %s after %d", e.Text, e.Phase, e.AfterCalls))
		case ToolCallOpened:
			got = append(got, fmt.Sprintf("opened %s %s", e.CallID, e.ToolID))
		case ToolStarted:
			got = append(got, "started "+string(e.CallID))
		}
	}
	want := []string{
		`reasoning "Found it." commentary after 0`, "opened call-1 demo.echo", `reasoning "Next."  after 1`, `text "It runs."  after 1`,
		"started call-1", `text "Fixed."  after 0`, `text "" answer after 0`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("deltas = %q, want %q", got, want)
	}
	if answer := result.FinalMessage.Parts; len(answer) != 1 || answer[0].Phase != models.TextPhaseAnswer {
		t.Errorf("final message = %+v, want its phase kept", answer)
	}
}

// The parts of a reply kept as it streams end where its phase changes and where
// the model made a call, so a client that reads them back knows what each was and
// where it stood.
func TestAKeptPartHoldsOneStretch(t *testing.T) {
	t.Parallel()
	journal := &journalTranscript{durable: true}
	long := strings.Repeat("a", replyPartBytes)
	call := func(id models.ToolCallID) models.ModelEvent {
		return models.ModelEvent{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: id, ToolID: "demo.echo"}}
	}
	s, err := NewSession(context.Background(), WithTranscript(journal), WithTools(&scriptedTool{}), WithModel(&testModel{scripts: [][]models.ModelEvent{{
		{Kind: models.ModelEventKindTextDelta, Text: "Looking.", Phase: models.TextPhaseCommentary},
		{Kind: models.ModelEventKindTextDelta, Text: "One.", Phase: models.TextPhaseAnswer},
		call("c1"),
		{Kind: models.ModelEventKindTextDelta, Text: long, Phase: models.TextPhaseAnswer},
		call("c2"),
		{Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls},
	}, {
		{Kind: models.ModelEventKindTextDelta, Text: long},
		{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn},
	}}}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(context.Background()) }()
	if _, err := s.Prompt(context.Background(), models.UserMessage("go")); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, write := range journal.writes {
		for _, event := range write {
			if part, ok := event.(ReplyPartKept); ok {
				got = append(got, fmt.Sprintf("%s after %d: %d", part.Phase, part.AfterCalls, len(part.Text)))
			}
		}
	}
	want := []string{"commentary after 0: 8", "answer after 0: 4", "answer after 1: 4096", " after 0: 4096"}
	if !slices.Equal(got, want) {
		t.Errorf("kept parts = %q, want %q", got, want)
	}
}
