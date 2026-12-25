package models_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// A reply that would pass its bound is refused at the event that passes it,
// and what CutOff keeps is the text received before it.
func TestReplyBuilderRefusesTheEventPastItsBound(t *testing.T) {
	reply := models.NewReplyBuilder(models.Message{ID: "m1"}, 8)
	if err := reply.Add(models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: "12345"}); err != nil {
		t.Fatal(err)
	}
	err := reply.Add(models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: "6789"})
	if err == nil || err.Code != models.CodeLimitExceeded || err.Details["limit"] != "MaxMessageBytes" {
		t.Fatalf("Add past the bound = %v, want limit_exceeded naming MaxMessageBytes", err)
	}
	cut := reply.CutOff()
	if cut.ID != "m1" || models.TextOf(cut) != "12345" || cut.StopReason != models.StopReasonCutOff {
		t.Fatalf("CutOff = %+v, want the first delta, cut off", cut)
	}
}

// A Tool Call without an ID, or with an ID already used, breaks the protocol.
func TestReplyBuilderRefusesABadToolCall(t *testing.T) {
	reply := models.NewReplyBuilder(models.Message{}, 0)
	call := models.ToolCall{ID: "c1", ToolID: "echo", Arguments: []byte(`{}`)}
	if err := reply.Add(models.ModelEvent{Kind: models.ModelEventKindToolCall, ToolCall: &call}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []*models.ToolCall{nil, {ToolID: "echo"}, &call} {
		if err := reply.Add(models.ModelEvent{Kind: models.ModelEventKindToolCall, ToolCall: bad}); err == nil || err.Code != models.CodeModelProtocolFailure {
			t.Errorf("Add(%+v) = %v, want model_protocol_failure", bad, err)
		}
	}
	if got := reply.Message().ToolCalls; len(got) != 1 {
		t.Fatalf("ToolCalls = %+v, want the one good call", got)
	}
	if reply.CutOff().ID != "" {
		t.Fatal("CutOff of a reply with no text is a Message, want none")
	}
}

// A refused event leaves the reply as it was: it takes no room under the bound
// and names no model.
func TestARefusedEventLeavesTheReplyAsItWas(t *testing.T) {
	reply := models.NewReplyBuilder(models.Message{Model: "asked"}, 10)
	call := models.ModelEvent{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: "1", ToolID: "t", Arguments: []byte("{}")}}
	if err := reply.Add(call); err != nil {
		t.Fatal(err)
	}
	again := call
	again.Model = "other"
	if err := reply.Add(again); err == nil {
		t.Fatal("the same call was taken twice")
	}
	if err := reply.Add(models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: "123456"}); err != nil {
		t.Fatalf("10 bytes of 10: %v", err)
	}
	if got := reply.Message().Model; got != "asked" {
		t.Fatalf("Model = %q, want the one before the refused event", got)
	}
}

// A Message taken while the reply goes on stays as it was taken.
func TestAMessageTakenEarlyDoesNotChange(t *testing.T) {
	reply := models.NewReplyBuilder(models.Message{}, 0)
	add := func(event models.ModelEvent) {
		t.Helper()
		if err := reply.Add(event); err != nil {
			t.Fatal(err)
		}
	}
	add(models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: "one"})
	early := reply.Message()
	add(models.ModelEvent{Kind: models.ModelEventKindTextDelta, Phase: models.TextPhaseAnswer})
	add(models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: " two", Phase: models.TextPhaseAnswer})
	if len(early.Parts) != 1 || early.Parts[0].Text != "one" || early.Parts[0].Phase != "" {
		t.Fatalf("the early Message became %+v", early.Parts)
	}
	if late := reply.Message().Parts; len(late) != 1 || late[0].Text != "one two" || late[0].Phase != models.TextPhaseAnswer {
		t.Fatalf("Parts = %+v, want one of the whole text", late)
	}
}

// A block is one Part however it streamed: a signature that comes after the
// text began goes to the reasoning before it, and does not split the text.
func TestABlockIsOnePart(t *testing.T) {
	reply := models.NewReplyBuilder(models.Message{}, 0)
	delta := func(kind models.ModelEventKind, text string) models.ModelEvent {
		return models.ModelEvent{Kind: kind, Text: text}
	}
	signed := func(artifact string) models.ModelEvent {
		return models.ModelEvent{Kind: models.ModelEventKindReasoningDone, ReasoningArtifact: []byte(artifact)}
	}
	for _, event := range []models.ModelEvent{
		delta(models.ModelEventKindReasoningDelta, "th"), delta(models.ModelEventKindReasoningDelta, "ink"),
		delta(models.ModelEventKindTextDelta, "an"), signed("s1"), delta(models.ModelEventKindTextDelta, "swer"),
		signed("s2"), delta(models.ModelEventKindReasoningDelta, "more"),
	} {
		if err := reply.Add(event); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, part := range reply.Message().Parts {
		got = append(got, string(part.Kind)+":"+part.Text+":"+string(part.Signature))
	}
	if want := []string{"reasoning:think:s1", "text:answer:", "reasoning::s2", "reasoning:more:"}; !slices.Equal(got, want) {
		t.Fatalf("Parts = %q, want %q", got, want)
	}
	if cut := reply.CutOff().Parts; len(cut) != 1 || cut[0].Text != "answer" {
		t.Fatalf("CutOff = %+v, want the text alone", cut)
	}
}

// A reply that called Tools stopped for them, whatever word its provider ended
// it with, unless the output limit cut it off.
func TestAReplyWithCallsStoppedForThem(t *testing.T) {
	call := models.ToolCall{ID: "c1", ToolID: "echo"}
	for told, want := range map[models.StopReason]models.StopReason{
		models.StopReasonEndTurn:   models.StopReasonToolCalls,
		"":                         models.StopReasonToolCalls,
		models.StopReasonMaxTokens: models.StopReasonMaxTokens,
	} {
		reply := models.NewReplyBuilder(models.Message{}, 0)
		for _, event := range []models.ModelEvent{{Kind: models.ModelEventKindToolCall, ToolCall: &call}, {Kind: models.ModelEventKindDone, StopReason: told}} {
			if err := reply.Add(event); err != nil {
				t.Fatal(err)
			}
		}
		if got := reply.Message().StopReason; got != want {
			t.Errorf("a Done of %q: StopReason = %q, want %q", told, got, want)
		}
	}
}

// A Done that says the reply ended in an error completes nothing: what came is
// no answer, whichever Model says so.
func TestADoneOfAnErrorIsRefused(t *testing.T) {
	reply := models.NewReplyBuilder(models.Message{ID: "m1"}, 0)
	if err := reply.Add(models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: "par"}); err != nil {
		t.Fatal(err)
	}
	err := reply.Add(models.ModelEvent{Kind: models.ModelEventKindDone, StopReason: models.StopReasonError})
	if err == nil || err.Code != models.CodeModelFailure || reply.Done() || models.TextOf(reply.CutOff()) != "par" {
		t.Fatalf("err = %v, done = %v, want a model_failure and the text kept as cut off", err, reply.Done())
	}
}

// A call for which nothing or null was written takes no arguments. The output
// limit may have cut the last call off before the first of them, so that one has
// none then, and nobody runs it. A call with a written {} is whole.
func TestACallWithNothingWrittenTakesNoArguments(t *testing.T) {
	for _, tc := range []struct {
		stop    models.StopReason
		written string
		want    string
	}{
		{models.StopReasonToolCalls, "", "{}"},
		{models.StopReasonToolCalls, " null", "{}"},
		{models.StopReasonMaxTokens, "", ""},
		{models.StopReasonMaxTokens, "null", ""},
		{models.StopReasonMaxTokens, "{}", "{}"},
		{models.StopReasonMaxTokens, `{"path":"a`, `{"path":"a`},
	} {
		reply := models.NewReplyBuilder(models.Message{}, 0)
		for _, event := range []models.ModelEvent{
			{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: "c1", ToolID: "echo"}},
			{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: "c2", ToolID: "echo", Arguments: []byte(tc.written)}},
			{Kind: models.ModelEventKindDone, StopReason: tc.stop},
		} {
			if err := reply.Add(event); err != nil {
				t.Fatal(err)
			}
		}
		calls := reply.Message().ToolCalls
		if string(calls[0].Arguments) != "{}" || string(calls[1].Arguments) != tc.want {
			t.Errorf("%q and a stop of %q: arguments %q and %q, want {} and %q", tc.written, tc.stop, calls[0].Arguments, calls[1].Arguments, tc.want)
		}
	}
}

// Text with no phase of its provider's is told by the reply it is in. A phase
// the provider gave stays, and parts text from the text beside it.
func TestPhaseOfTellsCommentaryFromAnAnswer(t *testing.T) {
	call := models.ToolCall{ID: "c1", ToolID: "echo"}
	text := models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: "said"}
	answer := models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: "named", Phase: models.TextPhaseAnswer}
	opened := models.ModelEvent{Kind: models.ModelEventKindToolCallOpened, ToolCall: &call}
	called := models.ModelEvent{Kind: models.ModelEventKindToolCall, ToolCall: &call}
	done := models.ModelEvent{Kind: models.ModelEventKindDone}
	for name, tc := range map[string]struct {
		events []models.ModelEvent
		want   []models.TextPhase
	}{
		"a reply that calls a Tool": {[]models.ModelEvent{text, opened, called, done}, []models.TextPhase{models.TextPhaseCommentary}},
		"a reply that calls none":   {[]models.ModelEvent{text, text, done}, []models.TextPhase{models.TextPhaseAnswer}},
		"a phase of the provider's": {[]models.ModelEvent{text, answer, called, done}, []models.TextPhase{models.TextPhaseCommentary, models.TextPhaseAnswer}},
		"reasoning":                 {[]models.ModelEvent{{Kind: models.ModelEventKindReasoningDelta, Text: "hm"}, done}, []models.TextPhase{""}},
	} {
		reply := models.NewReplyBuilder(models.Message{}, 0)
		for _, event := range tc.events {
			if err := reply.Add(event); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		m := reply.Message()
		var got []models.TextPhase
		for _, part := range m.Parts {
			got = append(got, m.PhaseOf(part))
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: phases = %q, want %q", name, got, tc.want)
		}
	}
	cut := models.NewReplyBuilder(models.Message{}, 0)
	if err := cut.Add(text); err != nil {
		t.Fatal(err)
	}
	if m := cut.CutOff(); m.PhaseOf(m.Parts[0]) != "" {
		t.Error("the text of a cut-off reply has a phase, want none: nobody knows what was to follow")
	}
	if m := models.UserMessage("hello"); m.PhaseOf(m.Parts[0]) != "" {
		t.Error("a person's message has a phase")
	}
}

// A Part says how many calls the Model had made before it, so a text that goes
// on after a call is a Part of its own. A cut-off reply has no calls, and its
// text is whole again.
func TestAPartKnowsTheCallsBeforeIt(t *testing.T) {
	reply := models.NewReplyBuilder(models.Message{ID: "m1"}, 0)
	for _, event := range []models.ModelEvent{
		{Kind: models.ModelEventKindTextDelta, Text: "one"},
		{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: "c1", ToolID: "echo"}},
		{Kind: models.ModelEventKindReasoningDone, ReasoningArtifact: []byte("signed")},
		{Kind: models.ModelEventKindTextDelta, Text: " two"},
	} {
		if err := reply.Add(event); err != nil {
			t.Fatal(err)
		}
	}
	var places []int
	for _, part := range reply.Message().Parts {
		places = append(places, part.AfterCalls)
	}
	if want := []int{0, 1, 1}; !slices.Equal(places, want) {
		t.Errorf("calls before each Part = %v, want %v", places, want)
	}
	if cut := reply.CutOff(); len(cut.Parts) != 1 || models.TextOf(cut) != "one two" {
		t.Errorf("CutOff = %+v, want one text", cut.Parts)
	}
}

// A reader of a reply finds each call after the Parts before it, and the Parts
// after the last call at the end. A reply that calls nothing is its Parts.
func TestAReplyIsReadInOrder(t *testing.T) {
	part := func(text string, calls int) models.ContentPart {
		return models.ContentPart{Kind: models.ContentKindText, Text: text, AfterCalls: calls}
	}
	calls := []models.ToolCall{{ID: "c1"}, {ID: "c2"}, {ID: "c3"}}
	for name, c := range map[string]struct {
		message models.Message
		want    string
	}{
		"parts between calls": {models.Message{Parts: []models.ContentPart{part("a", 0), part("b", 0), part("c", 2), part("d", 3)}, ToolCalls: calls}, "a b c1 c2 c c3 d"},
		"calls alone":         {models.Message{ToolCalls: calls}, "c1 c2 c3"},
		"no call":             {models.UserMessage("a"), "a"},
		"nothing":             {models.Message{}, ""},
		"a call left out":     {models.Message{Parts: []models.ContentPart{part("a", 0), part("b", 3)}, ToolCalls: calls[:1]}, "a c1 b"},
	} {
		var got []string
		for parts, call := range c.message.InOrder() {
			for _, p := range parts {
				got = append(got, p.Text)
			}
			if call != nil {
				got = append(got, string(call.ID))
			}
		}
		if read := strings.Join(got, " "); read != c.want {
			t.Errorf("%s: read %q, want %q", name, read, c.want)
		}
	}
	for range (models.Message{Parts: []models.ContentPart{part("a", 0)}, ToolCalls: calls}).InOrder() {
		break // a reader that stops is asked for no more
	}
}
