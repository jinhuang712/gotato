package gotato

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// estimateMessages is a history with every kind of Message estimateRequest
// sorts and ForModel reduces.
func estimateMessages() []models.Message {
	tagged := func(tag, body string) models.ContentPart {
		return models.ContentPart{Kind: models.ContentKindText, Text: "<" + tag + ">" + body + "</" + tag + ">", Metadata: map[string]string{MetaTag: tag}}
	}
	return []models.Message{
		{ID: "m1", Role: models.RoleUser, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "a <b> & \"c\" </segment> <recap>   café \xff"}}},
		{ID: "m2", Role: models.RoleAssistant, Parts: []models.ContentPart{
			{Kind: models.ContentKindReasoning, Text: "thinking <notice>", Signature: []byte{0, 1, 2, 255}},
			{Kind: models.ContentKindText, Text: "I'll call", Metadata: map[string]string{"k": "v"}},
		}, ToolCalls: []models.ToolCall{{ID: "c1", ToolID: "read", Arguments: []byte(`{"path":"<a>&b"}`), Signature: []byte("sig")}},
			Usage: models.Usage{InputTokens: 12, OutputTokens: 3}, StopReason: models.StopReasonToolCalls, Model: "m"},
		{ID: "m3", Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: "c1", Status: models.ToolResultStatusOK, Content: []models.ContentPart{
			{Kind: models.ContentKindText, Text: "result <tool_result> & more"},
			{Kind: models.ContentKindJSON, Text: `{"x":"</segment>"}`},
			{Kind: models.ContentKindImage, Data: []byte{1, 2, 3}, MIMEType: "image/png"},
		}, Metadata: map[string]string{"m": "1"}, LoadedTools: []string{"a.b"}}},
		{ID: "m4", Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: "c2", Status: models.ToolResultStatusFailed, SafeError: "bad <segment> input"}},
		{ID: "m5", Role: models.RoleUser, Parts: []models.ContentPart{tagged(TagSegment, "closed stretch <x>")}},
		{ID: "m6", Role: models.RoleUser, Parts: []models.ContentPart{tagged(TagRecap, "recap & so on")}},
		{ID: "m7", Role: models.RoleAssistant, Parts: []models.ContentPart{tagged(TagToolCalls, "call lines")}},
		newNotice(models.NoticeSourceService, `deploy "x" <y>`, "the build <b>broke</b>"),
		{ID: "m8", Role: models.RoleAssistant, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "half a repl"}}, StopReason: models.StopReasonCutOff},
		{ID: "m9", Role: models.RoleNotice, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "cut notice"}}, Notice: &models.NoticeInfo{Kind: "k"}, StopReason: models.StopReasonCutOff},
		{ID: "m10", Role: models.RoleAssistant, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "done"}}},
	}
}

// estimateByMessage is estimateRequest as it was first written: each Message
// reduced by ForModel and marshaled on its own.
func estimateByMessage(built ModelContext, request models.ModelRequest) ContextEstimate {
	tools, _ := json.Marshal(request.Tools)
	est := ContextEstimate{
		System:   estimatedTokens(len(request.SystemInstructions)),
		ToolDefs: estimatedTokens(len(tools)),
	}
	segments, history, results := 0, jsonBracketsBytes, 0
	for _, message := range built.Messages {
		sent := ForModel([]models.Message{message})
		if len(sent) == 0 {
			continue
		}
		encoded, _ := json.Marshal(sent[0])
		size := len(encoded) + 1
		switch {
		case message.ToolResult != nil:
			results += size
		case isSegmentMessage(&message):
			segments += size
		default:
			history += size
		}
	}
	est.Segments, est.History, est.ToolResults = estimatedTokens(segments), estimatedTokens(history), estimatedTokens(results)
	return est
}

// TestEstimateContextKeepsItsNumbers: the estimate of every part is the one
// marshaling each Message on its own gives, for estimateRequest and for the
// request a Turn sends, on any prefix of a history with every kind of Message.
func TestEstimateContextKeepsItsNumbers(t *testing.T) {
	messages := estimateMessages()
	tools := []models.ToolSpec{{ID: "read", Description: "reads <a> & b"}}
	for n := 0; n <= len(messages); n++ {
		built := ModelContext{SystemInstructions: "be <brief>", Messages: messages[:n]}
		request, _ := assembleRequest(built, tools)
		want := estimateByMessage(built, request)
		if got := estimateRequest(built, request); got != want {
			t.Fatalf("first %d Messages: estimateRequest = %+v, want %+v", n, got, want)
		}
		if got := estimateContext(built, request.Messages, request); got != want {
			t.Fatalf("first %d Messages: from the request = %+v, want %+v", n, got, want)
		}
	}
	all := ModelContext{Messages: messages}
	request, _ := assembleRequest(all, tools)
	if est := estimateRequest(all, request); est.Segments == 0 || est.History == 0 || est.ToolResults == 0 {
		t.Fatalf("every part should count: %+v", est)
	}
}

// TestContextBuiltKeepsItsEstimates: the context_built Event of a Turn carries
// the estimates marshaling each Message on its own gives.
func TestContextBuiltKeepsItsEstimates(t *testing.T) {
	model := &testModel{scripts: [][]models.ModelEvent{{{Kind: models.ModelEventKindTextDelta, Text: "ok"}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}}
	transcript := &recordingTranscript{messages: estimateMessages()}
	agent, err := NewSession(context.Background(), WithModel(model), WithInstruction("base <x>"), WithTranscript(transcript))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	inspection, err := agent.InspectContext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	stream, err := agent.Subscribe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := agent.Prompt(context.Background(), models.UserMessage("q")); err != nil {
		t.Fatal(err)
	}
	// The Turn sends the history, then the prompt, with the instruction and
	// tools the inspection shows.
	turn := ModelContext{Messages: append(estimateMessages(), models.UserMessage("q"))}
	want := estimateByMessage(turn, models.ModelRequest{SystemInstructions: inspection.Request.SystemInstructions, Tools: inspection.Request.Tools})
	for {
		event, err := stream.Next(context.Background())
		if err != nil {
			t.Fatal("no context_built Event")
		}
		built, ok := event.(ContextBuilt)
		if !ok {
			continue
		}
		got := ContextEstimate{System: built.EstimateSystemTokens, ToolDefs: built.EstimateToolDefsTokens, Segments: built.EstimateSegmentsTokens, History: built.EstimateHistoryTokens, ToolResults: built.EstimateToolResultsTokens}
		if got != want {
			t.Fatalf("context_built estimates = %+v, want %+v", got, want)
		}
		return
	}
}
