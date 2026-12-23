package core

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

func TestContextBuilderShapesModelViewAndEmitsEvent(t *testing.T) {
	t.Parallel()
	model := &testModel{scripts: [][]models.ModelEvent{{{Kind: models.ModelEventKindTextDelta, Text: "ok"}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}}
	builder := ContextBuilderFunc(func(_ context.Context, snapshot ContextSnapshot) (ModelContext, error) {
		// Keep only the last Message.
		return ModelContext{
			SystemInstructions: "override",
			Messages:           snapshot.Messages[len(snapshot.Messages)-1:],
			// A builder key that names a count must not replace the count.
			Metadata: map[string]string{"strategy": "last_only", "source_messages": "99", "dropped_messages": strconv.Itoa(len(snapshot.Messages) - 1)},
		}, nil
	})
	transcript := &recordingTranscript{messages: []models.Message{models.UserMessage("old"), models.AssistantMessage("older answer")}}
	agent, err := NewSession(context.Background(), WithModel(model), WithInstruction("base"), WithTranscript(transcript), WithContextBuilder(builder))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	stream, err := agent.Subscribe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := agent.Prompt(context.Background(), models.UserMessage("new")); err != nil {
		t.Fatal(err)
	}
	request := model.lastRequest()
	if request.SystemInstructions != "override\n\n"+TagsSentence || len(request.Messages) != 1 || models.TextOf(request.Messages[0]) != "new" {
		t.Fatalf("model saw %+v", request)
	}
	// The Session still has everything: Context is a projection.
	if got := len(transcript.Messages()); got != 4 {
		t.Fatalf("transcript length = %d, want 4", got)
	}
	var built *ContextBuilt
	for {
		event, err := stream.Next(context.Background())
		if err != nil {
			break
		}
		if e, ok := event.(ContextBuilt); ok {
			built = &e
		}
		if _, ok := event.(RunEnded); ok {
			break
		}
	}
	if built == nil {
		t.Fatal("no context_built event")
	}
	if built.Strategy != "last_only" || built.Messages != 1 || built.SourceMessages != 3 || built.SelectedMessages != 1 {
		t.Fatalf("ContextBuilt = %+v", *built)
	}
	// The builder kept the last user message: the instruction and that message
	// are the parts.
	if len(built.Parts) != 2 || built.Parts[0].Kind != ContextPartKindInstruction || built.Parts[1].Kind != ContextPartKindUser ||
		built.Parts[0].Tokens == 0 || built.Parts[1].Tokens == 0 {
		t.Fatalf("ContextBuilt parts = %+v", built.Parts)
	}
	if built.Metadata["source_messages"] != "99" || built.Metadata["dropped_messages"] != "2" || built.Metadata["strategy"] != "last_only" {
		t.Fatalf("ContextBuilt metadata = %v", built.Metadata)
	}
}

func TestContextBuilderFailureSettlesRun(t *testing.T) {
	t.Parallel()
	model := &testModel{scripts: [][]models.ModelEvent{{{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}}
	builder := ContextBuilderFunc(func(context.Context, ContextSnapshot) (ModelContext, error) {
		return ModelContext{}, errors.New("boom")
	})
	agent, err := NewSession(context.Background(), WithModel(model), WithContextBuilder(builder))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	result, err := agent.Prompt(context.Background(), models.UserMessage("hi"))
	if !models.IsCode(err, models.CodeExtensionFailure) || result.Status != RunStatusFailed {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestRenderBlocks(t *testing.T) {
	t.Parallel()
	got := renderBlocks([]ContextBlock{
		{Tag: "resource", Attrs: map[string]string{"path": "a.md", "lines": "1-2"}, Text: "x"},
		{Text: "bare"},
	})
	want := "<resource lines=\"1-2\" path=\"a.md\">x</resource>\nbare"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

// TestContextBuiltOldRecordReadsNoParts: a context_built written before the
// parts existed still decodes, the five estimates it may hold are dropped, and
// it reads no parts.
func TestContextBuiltOldRecordReadsNoParts(t *testing.T) {
	t.Parallel()
	old := `{"kind":"context_built","messages":3,"source_messages":3,"selected_messages":3,"prefix_hash":"abcd",` +
		`"prefix_messages":2,"system_bytes":10,"tools":1,"estimate_system_tokens":5,"estimate_history_tokens":9}`
	event, err := UnmarshalEvent([]byte(old))
	if err != nil {
		t.Fatal(err)
	}
	built, ok := event.(ContextBuilt)
	if !ok {
		t.Fatalf("decoded %T", event)
	}
	if built.Messages != 3 || built.PrefixHash != "abcd" || built.Tools != 1 || built.Parts != nil {
		t.Fatalf("old Event = %+v", built)
	}
	encoded, err := MarshalEvent(built)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "estimate_") || strings.Contains(string(encoded), `"parts"`) {
		t.Fatalf("encoded = %s", encoded)
	}
}
