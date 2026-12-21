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
// provider gave it, and the call the model begins to write, which makes the
// text before it commentary. A delta that only names a phase is sent on too.
func TestDeltasSayWhatTheReplyIs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	call := models.ToolCall{ID: "call-1", ToolID: "demo.echo", Arguments: []byte(`{"value":"x"}`)}
	model := &testModel{scripts: [][]models.ModelEvent{
		{
			{Kind: models.ModelEventKindReasoningDelta, Text: "Found it.", Phase: models.TextPhaseCommentary},
			{Kind: models.ModelEventKindToolCallOpened, ToolCall: &models.ToolCall{ID: call.ID, ToolID: call.ToolID}},
			{Kind: models.ModelEventKindToolCall, ToolCall: &call},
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
			got = append(got, fmt.Sprintf("reasoning %q %s", e.Text, e.Phase))
		case TextDelta:
			got = append(got, fmt.Sprintf("text %q %s", e.Text, e.Phase))
		case ToolCallOpened:
			got = append(got, fmt.Sprintf("opened %s %s", e.CallID, e.ToolID))
		case ToolStarted:
			got = append(got, "started "+string(e.CallID))
		}
	}
	want := []string{`reasoning "Found it." commentary`, "opened call-1 demo.echo", "started call-1", `text "Fixed." `, `text "" answer`}
	if !slices.Equal(got, want) {
		t.Errorf("deltas = %q, want %q", got, want)
	}
	if answer := result.FinalMessage.Parts; len(answer) != 1 || answer[0].Phase != models.TextPhaseAnswer {
		t.Errorf("final message = %+v, want its phase kept", answer)
	}
}

// The parts of a reply kept as it streams end where its phase changes, so a
// client that reads them back knows what each was.
func TestAKeptPartHoldsOnePhase(t *testing.T) {
	t.Parallel()
	journal := &journalTranscript{durable: true}
	long := strings.Repeat("a", replyPartBytes)
	s, err := NewSession(context.Background(), WithTranscript(journal), WithModel(&testModel{scripts: [][]models.ModelEvent{{
		{Kind: models.ModelEventKindTextDelta, Text: "Looking.", Phase: models.TextPhaseCommentary},
		{Kind: models.ModelEventKindTextDelta, Text: long, Phase: models.TextPhaseAnswer},
		{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn},
	}}}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(context.Background()) }()
	if _, err := s.Prompt(context.Background(), models.UserMessage("go")); err != nil {
		t.Fatal(err)
	}
	got := map[models.TextPhase]string{}
	for _, write := range journal.writes {
		for _, event := range write {
			if part, ok := event.(ReplyPartKept); ok {
				got[part.Phase] += part.Text
			}
		}
	}
	if len(got) != 2 || got[models.TextPhaseCommentary] != "Looking." || got[models.TextPhaseAnswer] != long {
		t.Errorf("kept parts by phase = %v", got)
	}
}
