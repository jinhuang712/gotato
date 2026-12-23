package core

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// estimateMessages is a history with every kind of Message estimateContext sorts:
// a Segment of three Messages, one of them a user message kept word for word,
// a user message, a reply with reasoning and two Tool calls, their results, a
// notice, and replies cut off mid-stream.
func estimateMessages() []models.Message {
	tagged := func(tag, body string) models.ContentPart {
		return models.ContentPart{Kind: models.ContentKindText, Text: "<" + tag + ">" + body + "</" + tag + ">", Metadata: map[string]string{MetaTag: tag}}
	}
	return []models.Message{
		{ID: "segment-1-1", Role: models.RoleUser, Parts: []models.ContentPart{tagged(TagSegment, "closed stretch <x>")}},
		{ID: "segment-1-2", Role: models.RoleUser, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "a question kept word for word"}}},
		{ID: "segment-1-3", Role: models.RoleAssistant, Parts: []models.ContentPart{tagged(TagToolCalls, "call lines"), tagged(TagRecap, "recap & so on")}},
		{ID: "m1", Role: models.RoleUser, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "a <b> & \"c\" </segment> <recap>   café \xff"}}},
		{ID: "m2", Role: models.RoleAssistant, Parts: []models.ContentPart{
			{Kind: models.ContentKindReasoning, Text: "thinking <system:x>", Signature: []byte{0, 1, 2, 255}},
			{Kind: models.ContentKindText, Text: "I'll call", Metadata: map[string]string{"k": "v"}},
		}, ToolCalls: []models.ToolCall{
			{ID: "c1", ToolID: "read", Arguments: []byte(`{"path":"<a>&b"}`), Signature: []byte("sig")},
			{ID: "c2", ToolID: "files.list", Arguments: []byte(`{}`)},
		}, StopReason: models.StopReasonToolCalls, Model: "m"},
		{ID: "m3", Role: models.RoleToolResult, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "result <tool_result> & more"}},
			ToolResult: &models.ToolResult{CallID: "c1", Status: models.ToolResultStatusOK, Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "result <tool_result> & more"}}}},
		{ID: "m4", Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: "c2", Status: models.ToolResultStatusFailed, SafeError: "bad <segment> input"}},
		newNotice(models.NoticeSourceService, `deploy "x" <y>`, "the build <b>broke</b>"),
		{ID: "m5", Role: models.RoleAssistant, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "half a repl"}}, StopReason: models.StopReasonCutOff},
		{ID: "m6", Role: models.RoleNotice, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "cut notice"}},
			Notice: &models.NoticeInfo{Kind: "k"}, StopReason: models.StopReasonCutOff},
		{ID: "m7", Role: models.RoleAssistant, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "done"}}},
	}
}

// An image counts by its pixels, width*height/750 tokens, and one whose size
// cannot be read counts as 1,600 tokens, whatever its bytes.
func TestImagePartCountsByItsPixels(t *testing.T) {
	t.Parallel()
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewGray(image.Rect(0, 0, 1000, 1000))); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		data []byte
		want int
	}{
		{"1000×1000 PNG", encoded.Bytes(), 1000 * 1000 / 750},
		{"undecodable", bytes.Repeat([]byte("x"), 500_000), 1600},
	} {
		message := models.Message{Role: models.RoleUser, Parts: []models.ContentPart{{Kind: models.ContentKindImage, MIMEType: "image/png", Data: tc.data}}}
		parts := estimateContext(ModelContext{Messages: []models.Message{message}}, models.ModelRequest{})
		user := slices.IndexFunc(parts, func(p ContextPart) bool { return p.Kind == ContextPartKindUser })
		if user < 0 || parts[user].Tokens != tc.want {
			t.Fatalf("%s: parts = %+v, want %d user tokens", tc.name, parts, tc.want)
		}
	}
}

// overFour is n bytes in tokens before the provider has counted anything.
func overFour(n int) int { return (n + 3) / 4 }

// TestContextPartsTellEachPieceApart: each piece of a request lands in its part,
// named as ContextPart says, sized by the bytes the model reads, once, over 4.
func TestContextPartsTellEachPieceApart(t *testing.T) {
	t.Parallel()
	messages := estimateMessages()
	built := ModelContext{SystemInstructions: "be <brief>", System: []ContextBlock{
		{Tag: "rules", Text: "one\ntwo"}, {Text: "plain text"}, {Tag: "skills", Attrs: map[string]string{"n": "2"}, Text: "s"},
	}, Messages: messages}
	tools := []models.ToolSpec{
		{ID: "read", Description: "reads <a> & b", InputSchema: []byte(`{"type":"object"}`)},
		{ID: "files.list", Description: "lists"},
		{ID: "files.stat", Description: "stats"},
	}
	request, _ := assembleRequest(built, tools)
	rules, skills := len("<rules>\none\ntwo\n</rules>")+1, len(`<skills n="2">s</skills>`)+1
	text := func(i int) int { return len(messages[i].Parts[0].Text) }
	want := []ContextPart{
		{Kind: ContextPartKindInstruction, Tokens: overFour(len(request.SystemInstructions) - rules - skills)},
		{Kind: ContextPartKindInstruction, Name: "rules", Tokens: overFour(rules)},
		{Kind: ContextPartKindInstruction, Name: "skills", Tokens: overFour(skills)},
		{Kind: ContextPartKindTools, Name: "files", Tokens: overFour(len("files.list") + len("lists") + len("files.stat") + len("stats"))},
		{Kind: ContextPartKindTools, Name: "read", Tokens: overFour(len("read") + len("reads <a> & b") + len(`{"type":"object"}`))},
		{Kind: ContextPartKindSegment, Name: "1", Tokens: overFour(text(0) + text(1) + text(2) + len(messages[2].Parts[1].Text))},
		{Kind: ContextPartKindUser, Tokens: overFour(text(3))},
		{Kind: ContextPartKindReasoning, Tokens: overFour(len("thinking <system:x>"))},
		{Kind: ContextPartKindReply, Tokens: overFour(len("I'll call") + len("done"))},
		{Kind: ContextPartKindToolCall, Name: "read", Tokens: overFour(len("c1") + len("read") + len(`{"path":"<a>&b"}`))},
		{Kind: ContextPartKindToolCall, Name: "files.list", Tokens: overFour(len("c2") + len("files.list") + len(`{}`))},
		{Kind: ContextPartKindToolResult, Name: "read", Tokens: overFour(len("c1") + text(5))},
		{Kind: ContextPartKindToolResult, Name: "files.list", Tokens: overFour(len("c2") + len("bad <segment> input"))},
		{Kind: ContextPartKindNotice, Tokens: overFour(len(renderNotice(messages[7])))},
	}
	if got := estimateContext(built, request); !slices.Equal(got, want) {
		t.Fatalf("parts =\n%+v\nwant\n%+v", got, want)
	}
}

// TestContextBuiltCarriesTheParts: the context_built Event of a Turn carries the
// parts of the request the Turn sends.
func TestContextBuiltCarriesTheParts(t *testing.T) {
	t.Parallel()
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
	want := estimateContext(turn, models.ModelRequest{SystemInstructions: inspection.Request.SystemInstructions, Tools: inspection.Request.Tools})
	for {
		event, err := stream.Next(context.Background())
		if err != nil {
			t.Fatal("no context_built Event")
		}
		built, ok := event.(ContextBuilt)
		if !ok {
			continue
		}
		if !slices.Equal(built.Parts, want) {
			t.Fatalf("context_built parts =\n%+v\nwant\n%+v", built.Parts, want)
		}
		return
	}
}

// A Cut-off reply counts when the model is sent it, with the notice of its
// cut, and counts nowhere when it is left out.
func TestACutOffReplyCountsOnlyWhenItIsSent(t *testing.T) {
	t.Parallel()
	cut := models.Message{Role: models.RoleAssistant, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "half a reply"}}, StopReason: models.StopReasonCutOff}
	told, _ := cutOffNotice(cut, models.CodeCanceled, true)
	if got := messagesBytes([]models.Message{cut}); got != 0 {
		t.Fatalf("a Cut-off reply with no notice counts %d bytes, want 0", got)
	}
	want := len("half a reply") + messageBytes(&told)
	if got := messagesBytes([]models.Message{cut, told}); got != want {
		t.Fatalf("a Cut-off reply with its notice counts %d bytes, want %d", got, want)
	}
	isReply := func(p ContextPart) bool { return p.Kind == ContextPartKindReply }
	if parts := estimateContext(ModelContext{Messages: []models.Message{cut}}, models.ModelRequest{}); slices.ContainsFunc(parts, isReply) {
		t.Fatalf("parts of a Cut-off reply with no notice = %+v, want no reply", parts)
	}
	parts := estimateContext(ModelContext{Messages: []models.Message{cut, told}}, models.ModelRequest{})
	reply := slices.IndexFunc(parts, isReply)
	if reply < 0 || parts[reply].Tokens != overFour(len("half a reply")) {
		t.Fatalf("parts = %+v, want the reply counted among the replies", parts)
	}
}
