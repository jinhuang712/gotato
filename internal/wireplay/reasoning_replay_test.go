package wireplay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
	"github.com/jinhuang712/gotato/models/wiretest"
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

// wireElements returns the elements of a request's conversation as JSON, one
// per message (Chat Completions), per item (Responses) or per content block
// with its role (Anthropic), without the cache_control marks, which move to the
// end by design.
func wireElements(t *testing.T, api string, body map[string]any) []string {
	t.Helper()
	var out []string
	add := func(v any) {
		b, err := json.Marshal(dropKey(v, "cache_control"))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(b))
	}
	switch api {
	case wiretest.APIResponses:
		items, _ := body["input"].([]any)
		for _, item := range items {
			add(item)
		}
	case wiretest.APIChat:
		messages, _ := body["messages"].([]any)
		for _, m := range messages {
			add(m)
		}
	case wiretest.APIGemini:
		contents, _ := body["contents"].([]any)
		for _, c := range contents {
			content, _ := c.(map[string]any)
			parts, _ := content["parts"].([]any)
			for _, part := range parts {
				add(map[string]any{"role": content["role"], "part": part})
			}
		}
	default:
		messages, _ := body["messages"].([]any)
		for _, m := range messages {
			message, _ := m.(map[string]any)
			blocks, _ := message["content"].([]any)
			for _, block := range blocks {
				add(map[string]any{"role": message["role"], "block": block})
			}
		}
	}
	return out
}

func dropKey(v any, key string) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, value := range x {
			if k != key {
				out[k] = dropKey(value, key)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = dropKey(x[i], key)
		}
		return out
	}
	return v
}

// reasoningElements counts the elements that carry the model's reasoning, in
// the wire API's own form: a thinking block, a reasoning item, a
// reasoning_content field.
func reasoningElements(api string, elements []string) int {
	n := 0
	for _, e := range elements {
		switch api {
		case wiretest.APIAnthropic:
			if strings.Contains(e, `"type":"thinking"`) || strings.Contains(e, `"type":"redacted_thinking"`) {
				n++
			}
		case wiretest.APIResponses:
			if strings.Contains(e, `"type":"reasoning"`) {
				n++
			}
		case wiretest.APIGemini:
			if strings.Contains(e, `"thought":true`) {
				n++
			}
		default:
			if strings.Contains(e, `"reasoning_content":"`) {
				n++
			}
		}
	}
	return n
}

// withoutReasoning is what the Client leaves of an earlier Round's elements
// when a new Round begins on a provider that takes the current Round's reasoning
// only: the thinking blocks and reasoning items are gone, and so is the ID of a
// Responses function call, which names the output its reasoning came with.
func withoutReasoning(t *testing.T, api string, elements []string) []string {
	t.Helper()
	var out []string
	for _, e := range elements {
		var v map[string]any
		if err := json.Unmarshal([]byte(e), &v); err != nil {
			t.Fatal(err)
		}
		switch api {
		case wiretest.APIAnthropic:
			if block, _ := v["block"].(map[string]any); block["type"] == "thinking" || block["type"] == "redacted_thinking" {
				continue
			}
		case wiretest.APIResponses:
			if v["type"] == "reasoning" {
				continue
			}
			if v["type"] == "function_call" {
				delete(v, "id")
			}
		}
		b, _ := json.Marshal(v)
		out = append(out, string(b))
	}
	return out
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestFakeRequestOnlyGrowsAtItsEndWithReasoning checks GOALS.md O3 on the
// bytes the Client sends when the replies carry reasoning, with the reasoning
// as each wire API's fake signs it. One Session plays four Runs, three of them
// with a tool loop, and every pair of consecutive requests is compared:
//
//   - inside a Round (a tool loop), the earlier request's elements come first
//     in the later one, byte for byte, reasoning included, and the reasoning is
//     still there;
//   - at a new Round, on a provider that takes the current Round's reasoning
//     only (Anthropic, OpenAI), the one change is that the earlier reasoning
//     is gone: what is left of the earlier elements comes first, byte for byte,
//     and no reasoning is sent. DeepSeek's wire API takes all of it back, so its
//     pairs never change;
//   - everything else in the body (the instruction, the tool list, the options,
//     the cache_control marks on both) is the same bytes in every pair.
func TestFakeRequestOnlyGrowsAtItsEndWithReasoning(t *testing.T) {
	roundOnly := map[string]bool{wiretest.APIAnthropic: true, wiretest.APIResponses: true}
	for _, wireAPI := range fakeWires {
		t.Run(wireAPI.name, func(t *testing.T) {
			fake, client := newFake(t, wireAPI)
			session, _ := newFakeSession(t, client)
			prompts := []string{"use-tool [quirk:reasoning]", "hello [quirk:reasoning]", "use-tool [quirk:reasoning]", "use-tool [quirk:reasoning]"}
			newRound := map[int]bool{}
			for i, prompt := range prompts {
				if i > 0 {
					newRound[len(fake.Requests())] = true
				}
				result, err := session.Prompt(context.Background(), models.UserMessage(prompt))
				if err != nil || result.Status != core.RunStatusCompleted {
					t.Fatalf("%q: %+v, %v", prompt, result, err)
				}
			}
			requests := fake.Requests()
			if len(requests) != 7 {
				t.Fatalf("%d requests, want 7", len(requests))
			}
			inLoop, atRound := 0, 0
			for n := 1; n < len(requests); n++ {
				prev, next := requests[n-1], requests[n]
				pair := fmt.Sprintf("requests %d and %d", n, n+1)
				if prev.Outcome != "ok" || next.Outcome != "ok" {
					t.Fatalf("%s: outcomes %s, %s", pair, prev.Outcome, next.Outcome)
				}
				for key, value := range prev.JSON {
					if key == "messages" && wireAPI.name != wiretest.APIResponses || key == "input" || key == "contents" && wireAPI.name == wiretest.APIGemini {
						continue
					}
					if a, b := mustJSON(t, value), mustJSON(t, next.JSON[key]); a != b {
						t.Errorf("%s: %q changed\nbefore: %.200s\n after: %.200s", pair, key, a, b)
					}
				}
				before, after := wireElements(t, wireAPI.name, prev.JSON), wireElements(t, wireAPI.name, next.JSON)
				if !newRound[n] {
					inLoop++
					if len(after) <= len(before) || !slices.Equal(before, after[:len(before)]) {
						t.Errorf("%s: inside a Round the earlier elements do not come first, byte for byte", pair)
					}
					if reasoningElements(wireAPI.name, after) == 0 || reasoningElements(wireAPI.name, after[:len(before)]) != reasoningElements(wireAPI.name, before) {
						t.Errorf("%s: the Round's reasoning is not replayed as it was", pair)
					}
					continue
				}
				atRound++
				want := before
				if roundOnly[wireAPI.name] {
					want = withoutReasoning(t, wireAPI.name, before)
				}
				if len(after) <= len(want) || !slices.Equal(want, after[:len(want)]) {
					t.Errorf("%s: at a new Round the earlier elements, less their reasoning, do not come first\nwant: %v\n got: %v", pair, want, after)
				}
				if roundOnly[wireAPI.name] && reasoningElements(wireAPI.name, after) != 0 {
					t.Errorf("%s: a new Round still sends reasoning of an earlier Round", pair)
				}
				if !roundOnly[wireAPI.name] && reasoningElements(wireAPI.name, after) < reasoningElements(wireAPI.name, before) {
					t.Errorf("%s: reasoning left the request", pair)
				}
			}
			if inLoop != 3 || atRound != 3 {
				t.Fatalf("%d pairs inside a Round and %d at a new Round, want 3 and 3", inLoop, atRound)
			}
		})
	}
}
