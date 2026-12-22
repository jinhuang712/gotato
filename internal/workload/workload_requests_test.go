package workload_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/store"
)

// This file checks two goals of GOALS.md on the reference workload, from the
// requests a model receives:
//
//   - O2, the same Record gives the same request: TestSameRecordSameRequest.
//   - O3, no unplanned change to the prefix: TestRequestOnlyGrowsAtItsEnd.
//
// A "request" is the JSON of the models.ModelRequest the model got, the
// value every provider encoder starts from. It holds the system instruction,
// the Messages as they go to the model (Message IDs, usage and the
// Executed flag are runtime fields and are not in it), the Tool specs, the
// options, the cache breakpoints and the cache key.

// loggingModel passes every request to inner, and keeps its JSON first.
type loggingModel struct {
	inner models.Model
	log   *requestLog
}

func (m loggingModel) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	b, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	m.log.add(b)
	return m.inner.Stream(ctx, request)
}

// Config states nothing: no window, no retention, no sampling.
func (m loggingModel) Config() models.ModelConfig { return models.ModelConfig{} }

// reasoningModel makes every reply of inner carry reasoning, with an artifact
// as a provider would sign it, so a Session holds reasoning in every Round.
type reasoningModel struct{ inner models.Model }

func (m reasoningModel) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	stream, err := m.inner.Stream(ctx, request)
	if err != nil {
		return nil, err
	}
	events := testkit.Script{
		{Kind: models.ModelEventKindReasoningDelta, Text: fmt.Sprintf("thinking about %d messages", len(request.Messages))},
		{Kind: models.ModelEventKindReasoningDone, ReasoningArtifact: fmt.Appendf(nil, "signature-%d", len(request.Messages))},
	}
	for {
		event, err := stream.Recv(ctx)
		if err != nil {
			break
		}
		events = append(events, event)
	}
	return testkit.NewReplayModel(events).Stream(ctx, request)
}

// Config states nothing: no window, no retention, no sampling.
func (m reasoningModel) Config() models.ModelConfig { return models.ModelConfig{} }

// playOptions change how playAcross plays a task.
type playOptions struct {
	// reasoning makes every reply carry reasoning.
	reasoning bool
	// compactAfter, when above 0, compacts the Session explicitly after that
	// many Runs, keeping the last two Messages (compaction.Compact).
	compactAfter int
}

// extraPrompts are added to a task with fewer Runs than the schedule has
// stages, so that every task is played as several Runs. The fake model
// answers all three from the history.
var extraPrompts = []string{"Thanks. And where is order 17?", "Which order numbers did I ask about?", "Thank you."}

// playAcross plays a task as several Runs on one Session, moving between
// Runs: Run 1 stays on instance a, Run 2 reloads on a new Runner of
// instance a, Run 3 is on instance b, Run 4 is back on a new Runner of
// instance a, and the cycle repeats. A Runner is closed before the next
// takes over. It returns the Session's ID and every request the model got,
// in order, over all Runners.
func playAcross(t *testing.T, st store.Store, task reftasks.Task, options playOptions) (string, [][]byte) {
	t.Helper()
	ctx := context.Background()
	log := &requestLog{}
	logged := task
	logged.Model = loggingModel{inner: task.Model, log: log}
	if options.reasoning {
		logged.Model = loggingModel{inner: reasoningModel{inner: task.Model}, log: log}
	}
	prompts := slices.Clone(task.Prompts)
	for len(prompts) < 4 {
		prompts = append(prompts, extraPrompts[len(prompts)-len(task.Prompts)])
	}
	stages := []string{"a", "a", "b", "a"}
	runner := taskRunner(t, st, logged, "a")
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: task.Name, Messages: task.History})
	if err != nil {
		t.Fatal(err)
	}
	for i, prompt := range prompts {
		if i > 0 {
			if i%len(stages) != 0 {
				// A new Runner is a reload, on instance a or b.
				if err := runner.Close(ctx); err != nil {
					t.Fatal(err)
				}
				runner = taskRunner(t, st, logged, stages[i%len(stages)])
			}
		}
		result, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: prompt})
		if err != nil {
			t.Fatalf("%s: Run %d on %s: %v", task.Name, i+1, runner.Instance(), err)
		}
		if result.Result.Status != core.RunStatusCompleted || result.Compacted {
			t.Fatalf("%s: Run %d ended %s (compacted %t)", task.Name, i+1, result.Result.Status, result.Compacted)
		}
		if options.compactAfter == i+1 {
			if _, err := runner.Compact(ctx, s.ID, compaction.CompactConfig{KeepMessages: 2}); err != nil {
				t.Fatal(err)
			}
		}
	}
	return s.ID, log.all()
}

// TestSameRecordSameRequest checks GOALS.md O2. Each reference task is
// played as several Runs on one Session, moving between instances and
// reloads. Then, for every request the model got in the play, the Record as
// it stood at that Turn (the stored Messages before the reply the request
// asked for) is written to a new Session, and three views build the request
// from it: instance a, instance b, and a new Runner of instance a (a reload).
// All three must give the bytes the model got in the play.
func TestSameRecordSameRequest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, task := range reftasks.ReferenceTasks() {
		t.Run(task.Name, func(t *testing.T) {
			t.Parallel()
			st := memStore()
			id, sent := playAcross(t, st, task, playOptions{})
			final, err := store.Open(ctx, st.Records, id)
			if err != nil {
				t.Fatal(err)
			}
			cacheKey, ok := final.Get(host.ReservedPrefix + "cache_key")
			if !ok || cacheKey == "" {
				cacheKey = host.CacheKey(id)
			}
			stored := final.Messages()
			if len(final.Compactions()) != 0 || len(final.Segments()) != 0 {
				t.Fatalf("%s compacted; the reference workload is played without compaction", task.Name)
			}

			viewA := taskRunner(t, st, task, "a")
			viewB := taskRunner(t, st, task, "b")
			reloaded := taskRunner(t, st, task, "a")
			views := []struct {
				name   string
				runner *host.Runner
			}{{"instance a", viewA}, {"instance b", viewB}, {"instance a after reload", reloaded}}

			identical := 0
			for turn, want := range sent {
				var request models.ModelRequest
				if err := json.Unmarshal(want, &request); err != nil {
					t.Fatal(err)
				}
				n := len(request.Messages)
				if n > len(stored) {
					t.Fatalf("Turn %d: request holds %d Messages, the Record %d", turn+1, n, len(stored))
				}
				// The Record as it stood at this Turn: a copy of its first n
				// Messages under the same cache key, which is the only part of
				// the Record's identity that reaches the request.
				prefixID := plantRecord(t, st, task.Name, cacheKey, stored[:n])
				for _, view := range views {
					report, err := view.runner.Inspect(ctx, prefixID, host.InspectConfig{})
					if err != nil {
						t.Fatal(err)
					}
					if got := jsonOf(t, report.Request); !bytes.Equal(got, want) {
						t.Errorf("Turn %d on %s: request differs from the one the model got\n got: %s\nwant: %s", turn+1, view.name, got, want)
					}
				}
				identical++
			}
			t.Logf("%d Turns, each built by %d views", identical, len(views))
			if identical != len(sent) || identical == 0 {
				t.Fatalf("%d of %d Turns compared", identical, len(sent))
			}
		})
	}
}

// TestRequestOnlyGrowsAtItsEnd checks the part of GOALS.md O3 that spans
// Runs, reloads and instances. Each reference task is played as several Runs
// on one Session (see playAcross). Every request must start with the bytes of
// the request before it: the same system instruction, the same Tools, the same
// options and cache key, the first two cache breakpoints (system, tools) the
// same, and the Messages of the earlier request first, byte for byte. The pairs
// cross Run boundaries, reloads and the change of instance.
//
// The exceptions guideline 2 in DESIGNS.md names do not occur in this play, and the test says
// why for each:
//   - A new Round leaving out the last Round's reasoning happens in the
//     model bridge's encoder (the RoundReasoning fact), after the
//     request is built. The ModelRequest carries every reasoning artifact, so
//     "with reasoning" plays tasks whose replies all carry reasoning and
//     requires the prefix to hold with it.
//   - A compaction and a merge of the oldest Segments: the play does not
//     compact (the Record holds no Compaction and no Segment), so no pair
//     may change.
func TestRequestOnlyGrowsAtItsEnd(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, withReasoning := range []bool{false, true} {
		name := "plain"
		if withReasoning {
			name = "with reasoning"
		}
		for _, task := range reftasks.ReferenceTasks() {
			t.Run(name+"/"+task.Name, func(t *testing.T) {
				t.Parallel()
				st := memStore()
				id, sent := playAcross(t, st, task, playOptions{reasoning: withReasoning})
				final, err := store.Open(ctx, st.Records, id)
				if err != nil {
					t.Fatal(err)
				}
				if len(final.Compactions()) != 0 || len(final.Segments()) != 0 {
					t.Fatalf("%s compacted, so a pair may change; the test allows no exception", task.Name)
				}
				if withReasoning {
					reasoned := 0
					for _, m := range final.Messages() {
						if m.Role == models.RoleAssistant && models.ReasoningOf(m) != "" {
							reasoned++
						}
					}
					if reasoned == 0 {
						t.Fatal("no stored reply holds reasoning")
					}
				}
				requests := decodeRequests(t, sent)
				t.Logf("%d request pairs", len(requests)-1)
				if len(requests) < 4 {
					t.Fatalf("only %d requests", len(requests))
				}
				for n := 1; n < len(requests); n++ {
					prev, next := requests[n-1], requests[n]
					pair := fmt.Sprintf("requests %d and %d", n, n+1)
					if prev.SystemInstructions != next.SystemInstructions {
						t.Errorf("%s: system instruction changed", pair)
					}
					if !bytes.Equal(jsonOf(t, prev.Tools), jsonOf(t, next.Tools)) {
						t.Errorf("%s: Tools changed", pair)
					}
					if !bytes.Equal(jsonOf(t, prev.Sampling), jsonOf(t, next.Sampling)) || prev.CacheKey != next.CacheKey {
						t.Errorf("%s: options or cache key changed", pair)
					}
					if len(prev.CacheBreakpoints) < 2 || len(next.CacheBreakpoints) < 2 ||
						!bytes.Equal(jsonOf(t, prev.CacheBreakpoints[:2]), jsonOf(t, next.CacheBreakpoints[:2])) {
						t.Errorf("%s: the system or Tools breakpoint changed", pair)
					}
					if len(next.Messages) < len(prev.Messages) {
						t.Errorf("%s: the later request has fewer Messages (%d, then %d)", pair, len(prev.Messages), len(next.Messages))
						continue
					}
					for i, message := range prev.Messages {
						if !bytes.Equal(jsonOf(t, message), jsonOf(t, next.Messages[i])) {
							t.Errorf("%s: Message %d changed\nbefore: %s\n after: %s", pair, i, jsonOf(t, message), jsonOf(t, next.Messages[i]))
							break
						}
					}
				}
			})
		}
	}
}

// wireBodies encodes every request with the model bridge for one wire API, as
// the model bridge would send it, and returns the JSON bodies.
func wireBodies(t *testing.T, api wireName, requests []models.ModelRequest) []map[string]json.RawMessage {
	t.Helper()
	var mu sync.Mutex
	var bodies []map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
			mu.Lock()
			bodies = append(bodies, body)
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "text/event-stream")
	}))
	defer server.Close()
	var wireAPI wire.API
	path := "/v1/chat/completions"
	switch api {
	case apiAnthropic:
		wireAPI, path = wire.AnthropicMessages{}, "/v1/messages"
	case apiResponses:
		wireAPI, path = wire.Responses{}, "/v1/responses"
	case apiGemini:
		wireAPI, path = wire.Gemini{}, "/v1beta/models/m:streamGenerateContent?alt=sse"
	default:
		wireAPI = wire.ChatCompletions{}
	}
	client, err := wire.New(wireAPI, wire.Connection{Endpoint: server.URL + path, APIKey: "k"}, models.ModelConfig{Name: "m", Facts: models.ModelFacts{Window: models.WindowUnknown()}})
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range requests {
		stream, err := client.Stream(context.Background(), request)
		if err != nil {
			t.Fatal(err)
		}
		_ = stream.Close()
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != len(requests) {
		t.Fatalf("%d bodies for %d requests", len(bodies), len(requests))
	}
	return bodies
}

// elementsOf decodes a JSON array into its elements, without cache_control.
func elementsOf(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	var items []any
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = string(jsonOf(t, stripCacheControl(item)))
	}
	return out
}

// TestWireRequestOnlyGrowsAtItsEnd checks O3 on the bytes the model bridge
// encodes, for every reference task, on each wire API. Each task is played as
// in TestRequestOnlyGrowsAtItsEnd, and the model bridge encodes its requests.
// Between two consecutive requests of a pair:
//
//   - the instruction and the tool list keep their bytes;
//   - the Messages of the earlier request come first in the later one, byte for
//     byte, but for the cache marks, which move to the end by design.
func TestWireRequestOnlyGrowsAtItsEnd(t *testing.T) {
	t.Parallel()
	wires := []wireFields{
		{apiAnthropic, "system", "tools", "messages"},
		{apiResponses, "instructions", "tools", "input"},
		{apiChat, "", "tools", "messages"},
		{apiGemini, "systemInstruction", "tools", "contents"},
	}
	for _, task := range reftasks.ReferenceTasks() {
		t.Run(task.Name, func(t *testing.T) {
			t.Parallel()
			_, sent := playAcross(t, memStore(), task, playOptions{})
			requests := decodeRequests(t, sent)
			for _, fields := range wires {
				t.Run(string(fields.api), func(t *testing.T) {
					t.Parallel()
					checkBodiesGrow(t, fields, wireBodies(t, fields.api, requests))
				})
			}
		})
	}
}

// wireFields names, for one wire API, the fields of a request body that hold
// the instruction (empty when it is a Message), the tool list and the Messages.
type wireFields struct {
	api                     wireName
	system, tools, messages string
}

// checkBodiesGrow checks each pair of consecutive request bodies.
func checkBodiesGrow(t *testing.T, fields wireFields, bodies []map[string]json.RawMessage) {
	t.Helper()
	for n := 1; n < len(bodies); n++ {
		prev, next := bodies[n-1], bodies[n]
		pair := fmt.Sprintf("requests %d and %d", n, n+1)
		if fields.system != "" && !bytes.Equal(prev[fields.system], next[fields.system]) {
			t.Errorf("%s: the instruction changed", pair)
		}
		if !bytes.Equal(prev[fields.tools], next[fields.tools]) {
			t.Errorf("%s: the tool list changed\nbefore: %s\n after: %s", pair, prev[fields.tools], next[fields.tools])
		}
		before, after := elementsOf(t, prev[fields.messages]), elementsOf(t, next[fields.messages])
		if len(after) < len(before) || !slices.Equal(before, after[:len(before)]) {
			t.Errorf("%s: the Messages of the earlier request do not come first, byte for byte", pair)
		}
	}
}

// TestToolListHoldsAcrossACompaction checks O3 on the tool_search task with an
// explicit compaction after Run 5: the compaction is the one pair where the
// earlier Messages do not come first, and the tool list keeps its bytes there
// as in every other pair.
func TestToolListHoldsAcrossACompaction(t *testing.T) {
	ctx := context.Background()
	st := memStore()
	id, sent := playAcross(t, st, reftasks.ToolSearchTask(), playOptions{compactAfter: 5})
	final, err := store.Open(ctx, st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(final.Compactions()) != 1 {
		t.Fatalf("%d compactions, want 1", len(final.Compactions()))
	}
	requests := decodeRequests(t, sent)
	rewritten := 0
	for n := 1; n < len(requests); n++ {
		prev, next := requests[n-1], requests[n]
		pair := fmt.Sprintf("requests %d and %d", n, n+1)
		if !bytes.Equal(jsonOf(t, prev.Tools), jsonOf(t, next.Tools)) {
			t.Errorf("%s: Tools changed", pair)
		}
		if len(next.Messages) < len(prev.Messages) || !bytes.Equal(jsonOf(t, prev.Messages), jsonOf(t, next.Messages[:len(prev.Messages)])) {
			rewritten++
		}
	}
	if rewritten != 1 {
		t.Fatalf("%d pairs rewrite earlier Messages, want the one at the compaction", rewritten)
	}
}

// TestSameRecordSameRequestAcrossACompaction checks O2 on the tool_search
// task, with a compaction after Run 5. At the end of every Run, the Session is
// inspected by the instance that ran it, by the other instance, and by a new
// Runner after a reload; the three build the same request. The Runs find Tools
// by name, by query and by listing a folded ToolSet, and every Run begins by
// resolving the ToolSets again.
func TestSameRecordSameRequestAcrossACompaction(t *testing.T) {
	ctx := context.Background()
	task := reftasks.ToolSearchTask()
	st := memStore()
	compared := 0
	stages := []string{"a", "a", "b", "a"}
	runner := taskRunner(t, st, task, "a")
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: task.Name})
	if err != nil {
		t.Fatal(err)
	}
	for i, prompt := range task.Prompts {
		if i%len(stages) != 0 {
			if err := runner.Close(ctx); err != nil {
				t.Fatal(err)
			}
			runner = taskRunner(t, st, task, stages[i%len(stages)])
		}
		if result, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: prompt}); err != nil || result.Result.Status != core.RunStatusCompleted {
			t.Fatalf("Run %d: %v (%s)", i+1, err, result.Result.Status)
		}
		if i+1 == 5 {
			if _, err := runner.Compact(ctx, s.ID, compaction.CompactConfig{KeepMessages: 2}); err != nil {
				t.Fatal(err)
			}
		}
		checkViewsAgree(t, st, task, runner, s.ID)
		compared++
	}
	if compared != len(task.Prompts) {
		t.Fatalf("compared %d Runs of %d", compared, len(task.Prompts))
	}
}

// checkViewsAgree inspects the Session id on runner, on another instance and on
// a new Runner of the same instance, and fails when they build other requests.
func checkViewsAgree(t *testing.T, st store.Store, task reftasks.Task, runner *host.Runner, id string) {
	t.Helper()
	ctx := context.Background()
	live, err := runner.Inspect(ctx, id, host.InspectConfig{})
	if err != nil {
		t.Fatal(err)
	}
	want := jsonOf(t, live.Request)
	for name, view := range map[string]*host.Runner{
		"the other instance":      taskRunner(t, st, task, "other"),
		"a new Runner (a reload)": taskRunner(t, st, task, runner.Instance()),
	} {
		report, err := view.Inspect(ctx, id, host.InspectConfig{})
		if err != nil {
			t.Fatal(err)
		}
		if got := jsonOf(t, report.Request); !bytes.Equal(got, want) {
			t.Fatalf("%s builds another request after %d Messages\n got: %.300s\nwant: %.300s", name, len(live.Request.Messages), got, want)
		}
	}
}
