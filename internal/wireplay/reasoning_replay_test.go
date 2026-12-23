package wireplay

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// Claude and OpenAI need back only the reasoning of the tool loop in
// progress. Sending every earlier Round's reasoning would keep it in the
// window, and on the bill, for as long as the Session lives, which can be
// weeks. Only the replies after the last user Message keep their reasoning.
func TestRoundReasoningModelsSendOnlyTheCurrentRoundsReasoning(t *testing.T) {
	for _, api := range wireAPIs {
		tc := struct{ api API }{api}
		t.Run(string(tc.api), func(t *testing.T) {
			rules := models.ModelFacts{RoundReasoning: true}
			body := encodeWith(t, tc.api, rules, twoRounds(tc.api))
			for _, earlier := range []string{"r1", "r2"} {
				if strings.Contains(body, sentReasoning(tc.api, earlier)) {
					t.Errorf("a new Round still sends the earlier Round's reasoning %s:\n%s", earlier, body)
				}
			}
			if !strings.Contains(body, sentReasoning(tc.api, "r3")) {
				t.Errorf("the current Round's tool loop lost its reasoning:\n%s", body)
			}
			if !strings.Contains(body, "first answer") {
				t.Errorf("the earlier Round's answer is gone:\n%s", body)
			}
			loop := encodeWith(t, tc.api, rules, twoRounds(tc.api)[:3])
			if !strings.Contains(loop, sentReasoning(tc.api, "r1")) {
				t.Errorf("the first Round's tool loop lost its reasoning:\n%s", loop)
			}
		})
	}
}

// On Responses, an earlier Round's function call loses its item ID with its
// reasoning item, so no item names an output whose reasoning is gone.
func TestResponsesLeavesOutTheItemIDsOfEarlierRounds(t *testing.T) {
	messages := twoRounds(APIResponses)
	messages[1].ToolCalls = []models.ToolCall{{ID: "c1|fc_1", ToolID: "echo", Arguments: []byte(`{}`)}}
	messages[5].ToolCalls = []models.ToolCall{{ID: "c3|fc_3", ToolID: "echo", Arguments: []byte(`{}`)}}
	openai := encodeWith(t, APIResponses, models.ModelFacts{RoundReasoning: true}, messages)
	if strings.Contains(openai, "fc_1") || !strings.Contains(openai, `"call_id":"c1"`) {
		t.Errorf("the earlier Round's call keeps its item ID, or lost its call:\n%s", openai)
	}
	if !strings.Contains(openai, "fc_3") {
		t.Errorf("the current Round's call lost its item ID:\n%s", openai)
	}
	if other := encodeWith(t, APIResponses, models.ModelFacts{}, messages); !strings.Contains(other, "fc_1") {
		t.Errorf("a model that takes all reasoning lost an item ID:\n%s", other)
	}
}

// DeepSeek refuses a request that leaves out any earlier reasoning_content
// once tools are in play, and any model whose facts say nothing may do the
// same. A model with no stated facts gets every reasoning artifact back, and
// no field or header the Client adds only for a stated fact.
func TestAModelWithNoStatedFactsGetsEveryReasoningAndNothingElse(t *testing.T) {
	for _, api := range wireAPIs {
		t.Run(string(api), func(t *testing.T) {
			body := encodeWith(t, api, models.ModelFacts{}, twoRounds(api))
			for _, label := range []string{"r1", "r2", "r3"} {
				if !strings.Contains(body, sentReasoning(api, label)) {
					t.Errorf("reasoning %s is missing:\n%s", label, body)
				}
			}
			fields := topLevel(t, body)
			for _, field := range []string{"thinking", "prompt_cache_options", "prompt_cache_retention"} {
				if _, ok := fields[field]; ok {
					t.Errorf("the request carries %s:\n%s", field, body)
				}
			}
			if strings.Contains(body, `"ttl"`) {
				t.Errorf("the request carries a cache ttl:\n%s", body)
			}
		})
	}
}

// thinkingToolCall is an Anthropic reply that thinks, signs its thinking
// with signature, and calls echo.
func thinkingToolCall(signature string) []string {
	return []string{
		`{"type":"message_start","message":{"usage":{"input_tokens":5,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"plan"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"` + signature + `"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_1","name":"echo","input":{}}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{}"}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":7}}`,
		`{"type":"message_stop"}`,
	}
}

// failAfterOneTurn is a TurnPreparer that fails every Turn but the first, so a
// Run stops after one Turn with the Steer of that Turn already committed.
type failAfterOneTurn struct{}

func (failAfterOneTurn) PrepareTurn(_ context.Context, pending core.PendingTurn) (core.TurnPrepared, error) {
	if pending.Turn > 1 {
		return core.TurnPrepared{}, errors.New("stop after one Turn")
	}
	return core.TurnPrepared{}, nil
}

// A Steer is the user speaking, so it starts a new Round: the request after
// it no longer carries the reasoning before it. A Continue without a new
// prompt stays in the Round it resumes, so the tool loop it picks up keeps its
// reasoning. The first Run stops after one Turn, with the Steer committed at
// that Turn's end, and a Continue makes the next request.
func TestASteerStartsANewRoundAndAContinueDoesNot(t *testing.T) {
	for _, steer := range []bool{false, true} {
		var (
			mu     sync.Mutex
			bodies []string
			live   *core.Session
		)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			data, _ := io.ReadAll(r.Body)
			mu.Lock()
			bodies = append(bodies, string(data))
			calls, target := len(bodies), live
			mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			if calls == 1 {
				if steer {
					if err := target.Steer(context.Background(), models.UserMessage("also check b")); err != nil {
						t.Errorf("steer: %v", err)
					}
				}
				for _, event := range thinkingToolCall("sig-r1") {
					writeSSE(t, w, event)
				}
				return
			}
			for _, event := range textReply[APIAnthropicMessages] {
				writeSSE(t, w, event)
			}
		}))
		client, err := wire.New(wire.AnthropicMessages{}, wire.Connection{Endpoint: server.URL, APIKey: "k"}, modelOf(models.ModelFacts{RoundReasoning: true}))
		if err != nil {
			t.Fatal(err)
		}
		created, err := core.NewSession(context.Background(), core.WithModel(client), core.WithExtension(failAfterOneTurn{}), core.WithTools(testkit.NewFakeTool("echo", "echoed")))
		if err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		live = created
		mu.Unlock()
		ctx := context.Background()
		first, _ := created.Prompt(ctx, models.UserMessage("check a"))
		if first.Status != core.RunStatusFailed {
			t.Fatalf("steer=%v: the first Run settled %q, want failed at its second Turn", steer, first.Status)
		}
		if _, err := created.Continue(ctx); err != nil {
			t.Fatal(err)
		}
		_ = created.Close(ctx)
		server.Close()
		if len(bodies) != 2 {
			t.Fatalf("steer=%v: %d requests, want 2", steer, len(bodies))
		}
		next := bodies[1]
		has := strings.Contains(next, "sig-r1")
		if steer && has {
			t.Errorf("the request after a Steer still sends the reasoning before it:\n%s", next)
		}
		if !steer && !has {
			t.Errorf("a Continue in the same Round lost its reasoning:\n%s", next)
		}
		if steer && !strings.Contains(next, "also check b") {
			t.Errorf("the Steer was not sent:\n%s", next)
		}
	}
}

// A model whose facts say ThinkingBinding checks the prefix a thinking block
// was written under, so it is asked to drop a block whose prefix changed
// instead of refusing the request. block_binding lives in the thinking
// object, and "adaptive" is its default, so it changes nothing else. A model
// without the fact gets no thinking object: "adaptive" would turn thinking on
// for a model that does not take it.
func TestAnthropicBindsThinkingOnlyWhereTheFactIsStated(t *testing.T) {
	const binding = `{"type":"adaptive","block_binding":{"prefix_mismatch_behavior":"drop_block"}}`
	for _, tc := range []struct {
		facts models.ModelFacts
		want  bool
	}{
		{models.ModelFacts{ThinkingBinding: true}, true},
		{models.ModelFacts{ThinkingBinding: true, RoundReasoning: true}, true},
		{models.ModelFacts{RoundReasoning: true}, false},
		{models.ModelFacts{}, false},
	} {
		body := encodeWith(t, APIAnthropicMessages, tc.facts, twoRounds(APIAnthropicMessages))
		thinking, ok := topLevel(t, body)["thinking"]
		if ok != tc.want {
			t.Errorf("%+v: thinking sent = %v, want %v", tc.facts, ok, tc.want)
			continue
		}
		if ok && string(thinking) != binding {
			t.Errorf("%+v: thinking = %s, want %s", tc.facts, thinking, binding)
		}
	}
}

// Leaving the last Round's reasoning out changes the request from its first
// thinking block on, so the cache entry at the end of the last request no
// longer matches. A marker on the last user Message before the end keeps a
// match: the Round's start, whose prefix every request since has shared.
func TestAnthropicMarksTheRoundsStartForTheCache(t *testing.T) {
	marked := func(body, text string) bool {
		t.Helper()
		var request struct {
			Messages []struct {
				Content []map[string]any `json:"content"`
			} `json:"messages"`
		}
		if err := json.Unmarshal([]byte(body), &request); err != nil {
			t.Fatal(err)
		}
		for _, message := range request.Messages {
			for _, block := range message.Content {
				if block["text"] == text {
					_, ok := block["cache_control"]
					return ok
				}
			}
		}
		t.Fatalf("no block with text %q", text)
		return false
	}
	claude := models.ModelFacts{RoundReasoning: true}
	newRound := twoRounds(APIAnthropicMessages)[:5]
	if !marked(encodeWith(t, APIAnthropicMessages, claude, newRound), "q1") {
		t.Error("the first request of a Round does not mark the start of the Round before it")
	}
	if !marked(encodeWith(t, APIAnthropicMessages, claude, twoRounds(APIAnthropicMessages)), "q2") {
		t.Error("a request in a tool loop does not mark the start of its Round")
	}
	if marked(encodeWith(t, APIAnthropicMessages, models.ModelFacts{}, newRound), "q1") {
		t.Error("a model that takes all reasoning got a marker it does not need: its prefix only grows")
	}
}

// The request depends only on the Record and the configuration, so another
// instance that loads the Session sends the same bytes.
func TestTheRequestIsTheSameAfterAReload(t *testing.T) {
	var (
		mu     sync.Mutex
		bodies []string
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(data))
		calls := len(bodies)
		mu.Unlock()
		switch calls {
		case 1:
			w.Header().Set("Content-Type", "text/event-stream")
			for _, event := range thinkingToolCall("sig-r1") {
				writeSSE(t, w, event)
			}
		case 2:
			w.Header().Set("Content-Type", "text/event-stream")
			for _, event := range textReply[APIAnthropicMessages] {
				writeSSE(t, w, event)
			}
		default:
			// The second Run stops at its first call, so the Record ends
			// with the prompt that call carried.
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"stop here"}}`))
		}
	}))
	defer server.Close()
	client, err := wire.New(wire.AnthropicMessages{}, wire.Connection{Endpoint: server.URL, APIKey: "k"}, modelOf(models.ModelFacts{RoundReasoning: true}))
	if err != nil {
		t.Fatal(err)
	}
	agents := profile.NewRegistry(nil)
	if err := agents.RegisterAgentProfileInline(profile.AgentProfile{Name: "a", Model: client, Instruction: "sys", Tools: []models.Tool{testkit.NewFakeTool("echo", "echoed")}}); err != nil {
		t.Fatal(err)
	}
	mem := store.NewMemoryStore()
	st := store.Store{Records: mem, Liveness: mem}
	first, err := host.New(host.Config{Store: st, Profiles: agents, DefaultAgent: "a"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	run, err := first.Run(ctx, host.RunRequest{Agent: "a", Prompt: "q1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Run(ctx, host.RunRequest{SessionID: run.SessionID, Prompt: "q2"}); err == nil {
		t.Fatal("the second Run did not stop")
	}
	if len(bodies) != 3 {
		t.Fatalf("%d requests, want 3", len(bodies))
	}
	sent := bodies[2]
	if strings.Contains(sent, "sig-r1") {
		t.Fatalf("the second Round still sends the first Round's reasoning:\n%s", sent)
	}
	second, err := host.New(host.Config{Store: st, Profiles: agents, DefaultAgent: "a"})
	if err != nil {
		t.Fatal(err)
	}
	for name, runner := range map[string]*host.Runner{"the writing instance": first, "another instance": second} {
		report, err := runner.Inspect(ctx, run.SessionID, host.InspectConfig{})
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := wire.AnthropicMessages{}.Encode(wire.Call{Model: client.Config(), Request: report.Request})
		if err != nil {
			t.Fatal(err)
		}
		if body := encoded.Body; string(body) != sent {
			t.Errorf("%s builds another request:\n got %s\nsent %s", name, body, sent)
		}
	}
}
