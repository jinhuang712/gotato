package wireplay

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
)

// A Client that calls the model again says so: the Session stores a
// model_retried Event with the attempt, the wait, and why, without the
// provider's own text.
func TestClientRetryIsAnEvent(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "secret provider detail", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer server.Close()
	client, err := testClient(wire.ChatCompletions{}, server.URL, 1)
	if err != nil {
		t.Fatal(err)
	}
	session, err := core.NewSession(context.Background(), core.WithModel(client))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	recorder := testkit.RecordEvents(session)
	if _, err := session.Prompt(context.Background(), models.UserMessage("hi")); err != nil {
		t.Fatal(err)
	}
	retries := recorder.OfKind(core.EventKindModelRetried)
	if len(retries) != 1 {
		t.Fatalf("model_retried Events = %d, want 1: %v", len(retries), recorder.Kinds())
	}
	retried, ok := retries[0].(core.ModelRetried)
	if !ok {
		t.Fatalf("retries[0] = %T, want core.ModelRetried", retries[0])
	}
	if retried.Attempt != 1 || retried.Error != "the provider answered 503" || retried.RunID == "" || retried.Number == 0 {
		t.Fatalf("model_retried = %+v", retried)
	}
	kinds := recorder.Kinds()
	retry, reply := -1, -1
	for i, kind := range kinds {
		switch kind {
		case core.EventKindModelRetried:
			retry = i
		case core.EventKindReplyEnded:
			reply = i
		}
	}
	if retry < 0 || reply < retry {
		t.Fatalf("the retry came after the reply ended: %v", kinds)
	}
}

// Every wire API reports its retries the same way: one model_retried Event
// per repeated request, with the attempt, the wait and why. The four APIs
// share one table so they cannot drift apart again.
func TestEveryAPIReportsRetriesAsEvents(t *testing.T) {
	apis := []struct {
		name  string
		wire  wire.API
		reply func(t *testing.T, w http.ResponseWriter)
	}{
		{"chat completions", wire.ChatCompletions{}, func(_ *testing.T, w http.ResponseWriter) {
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n"))
		}},
		{"anthropic messages", wire.AnthropicMessages{}, func(t *testing.T, w http.ResponseWriter) {
			t.Helper()
			writeSSE(t, w, `{"type":"message_start","message":{"usage":{"input_tokens":1}}}`)
			writeSSE(t, w, `{"type":"message_stop"}`)
		}},
		{"openai responses", wire.Responses{}, func(t *testing.T, w http.ResponseWriter) {
			t.Helper()
			writeSSE(t, w, `{"type":"response.completed","response":{"id":"resp_1","status":"completed","usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}}`)
		}},
		{"google gemini", wire.Gemini{}, func(t *testing.T, w http.ResponseWriter) {
			t.Helper()
			writeSSE(t, w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP"}]}`)
		}},
	}
	failures := []struct {
		name  string
		fail  func(t *testing.T, w http.ResponseWriter)
		error string
	}{
		{"status", func(_ *testing.T, w http.ResponseWriter) {
			http.Error(w, "secret provider detail", http.StatusServiceUnavailable)
		}, "the provider answered 503"},
		{"transport", func(t *testing.T, w http.ResponseWriter) {
			t.Helper()
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Errorf("hijack: %v", err)
				return
			}
			_ = conn.Close()
		}, "the request could not be sent"},
	}
	for _, api := range apis {
		for _, failure := range failures {
			t.Run(api.name+"/"+failure.name, func(t *testing.T) {
				var calls atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					if calls.Add(1) == 1 {
						failure.fail(t, w)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					api.reply(t, w)
				}))
				defer server.Close()
				client, err := testClient(api.wire, server.URL, 1)
				if err != nil {
					t.Fatal(err)
				}
				session, err := core.NewSession(context.Background(), core.WithModel(client))
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = session.Close(context.Background()) }()
				recorder := testkit.RecordEvents(session)
				if _, err := session.Prompt(context.Background(), models.UserMessage("hi")); err != nil {
					t.Fatal(err)
				}
				retries := recorder.OfKind(core.EventKindModelRetried)
				if len(retries) != 1 {
					t.Fatalf("model_retried Events = %d, want 1: %v", len(retries), recorder.Kinds())
				}
				retried, ok := retries[0].(core.ModelRetried)
				if !ok {
					t.Fatalf("retries[0] = %T, want core.ModelRetried", retries[0])
				}
				if retried.Attempt != 1 || retried.WaitMS <= 0 || retried.Error != failure.error {
					t.Fatalf("model_retried = %+v, want attempt 1, a wait, %q", retried, failure.error)
				}
			})
		}
	}
}
