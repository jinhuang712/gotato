package wireplay

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
)

// chatRequest and chatMessage read the parts of a Chat Completions request
// that the tests look at, by the names of the provider's format.
type chatRequest struct {
	Messages []chatMessage `json:"messages"`
}

type chatMessage struct {
	Role             string `json:"role"`
	Content          string `json:"content"`
	ReasoningContent string `json:"reasoning_content"`
	ToolCalls        []struct {
		Function struct {
			Arguments string `json:"arguments"`
		} `json:"function"`
	} `json:"tool_calls"`
}

// Observed in Mow: a DeepSeek Worker failed after 70 turns with HTTP 400
// "The `reasoning_content` in the thinking mode must be passed back to the
// API." The chat-completions stream carried reasoning_content that the
// Client dropped, so the next request could not send it back. Reasoning
// deltas become reasoning events, and an assistant message's reasoning is
// replayed as reasoning_content, never mixed into content.
func TestChatReasoningContentIsKeptAndPassedBack(t *testing.T) {
	var second chatRequest
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if calls == 2 {
			second = req
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"think \"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"hard\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer server.Close()
	client, err := wire.New(wire.ChatCompletions{}, wire.Connection{Endpoint: server.URL, APIKey: "k"}, modelOf(models.ModelFacts{}))
	if err != nil {
		t.Fatal(err)
	}
	agent, err := gotato.NewSession(context.Background(), gotato.WithModel(client))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	first, err := agent.Prompt(context.Background(), models.UserMessage("q1"))
	if err != nil {
		t.Fatal(err)
	}
	if models.TextOf(*first.FinalMessage) != "answer" || models.ReasoningOf(*first.FinalMessage) != "think hard" {
		t.Fatalf("stored reply: text %q, reasoning %q", models.TextOf(*first.FinalMessage), models.ReasoningOf(*first.FinalMessage))
	}
	if _, err := agent.Prompt(context.Background(), models.UserMessage("q2")); err != nil {
		t.Fatal(err)
	}
	var assistant *chatMessage
	for i := range second.Messages {
		if second.Messages[i].Role == "assistant" {
			assistant = &second.Messages[i]
		}
	}
	if assistant == nil || assistant.ReasoningContent != "think hard" || assistant.Content != "answer" {
		t.Fatalf("replayed assistant message = %+v", assistant)
	}
}
