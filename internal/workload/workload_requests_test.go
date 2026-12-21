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
	"github.com/jinhuang712/gotato/core/ref"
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
					if hasCatalog(prev) || hasCatalog(next) {
						checkToolLoading(t, pair, prev, next)
					} else if !bytes.Equal(jsonOf(t, prev.Tools), jsonOf(t, next.Tools)) {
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

// This file checks O3 and O2 on the tool_search task, a Session whose Tools
// load and unload (GOALS.md → O3 → Tools that load).

// hasCatalog says the request is a Session's with a catalog of loadable Tools.
func hasCatalog(request models.ModelRequest) bool {
	return len(request.LoadedTools) > 0 || len(request.UnloadedTools) > 0
}

// catalogOf returns, by ID, the JSON of every catalog Tool of a request,
// loaded or not.
func catalogOf(t *testing.T, request models.ModelRequest) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, spec := range request.Tools {
		if slices.Contains(request.LoadedTools, spec.ID) {
			out[spec.ID] = string(jsonOf(t, spec))
		}
	}
	for _, spec := range request.UnloadedTools {
		out[spec.ID] = string(jsonOf(t, spec))
	}
	return out
}

// loadsBetween returns the IDs the Tool Results of the Messages next adds to
// prev list as loaded.
func loadsBetween(prev, next models.ModelRequest) []string {
	var ids []string
	for _, message := range next.Messages[min(len(prev.Messages), len(next.Messages)):] {
		if message.ToolResult != nil {
			for _, id := range message.ToolResult.LoadedTools {
				if !slices.Contains(prev.LoadedTools, id) && !slices.Contains(ids, id) {
					ids = append(ids, id)
				}
			}
		}
	}
	slices.Sort(ids)
	return ids
}

// checkToolLoading checks the tools of two consecutive requests of a Session
// that does not compact between them. What the Model can reach is the same:
// every catalog Tool, loaded or not, has the same spec in both. The Tools that
// are not in the catalog are the same. What differs is which catalog Tools are
// loaded, and the loaded ones of the later request are the earlier ones and
// those the Tool Results added between the two request list as loaded, no more.
func checkToolLoading(t *testing.T, pair string, prev, next models.ModelRequest) {
	t.Helper()
	if before, after := catalogOf(t, prev), catalogOf(t, next); fmt.Sprint(before) != fmt.Sprint(after) {
		t.Errorf("%s: the catalog changed\nbefore: %v\n after: %v", pair, before, after)
	}
	plain := func(request models.ModelRequest) []string {
		var out []string
		for _, spec := range request.Tools {
			if !slices.Contains(request.LoadedTools, spec.ID) {
				out = append(out, string(jsonOf(t, spec)))
			}
		}
		return out
	}
	if !slices.Equal(plain(prev), plain(next)) {
		t.Errorf("%s: a Tool outside the catalog changed", pair)
	}
	want := append(slices.Clone(prev.LoadedTools), loadsBetween(prev, next)...)
	slices.Sort(want)
	got := slices.Clone(next.LoadedTools)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("%s: loaded Tools %v, want the earlier ones and the new loads: %v", pair, got, want)
	}
}

// wireBodies encodes every request with the model bridge for one wire API and
// deferred form, as the model bridge would send it, and returns the JSON bodies and the form the Client used.
func wireBodies(t *testing.T, api wireName, form wire.DeferredForm, requests []models.ModelRequest) ([]map[string]json.RawMessage, wire.DeferredForm) {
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
	// Chat Completions has only the list form.
	var wireAPI wire.API
	path := "/v1/chat/completions"
	used := form
	switch api {
	case apiAnthropic:
		wireAPI, path = wire.AnthropicMessages{Deferred: form}, "/v1/messages"
	case apiResponses:
		wireAPI, path = wire.Responses{Deferred: form}, "/v1/responses"
	case apiGemini:
		wireAPI, path, used = wire.Gemini{}, "/v1beta/models/m:streamGenerateContent?alt=sse", wire.DeferredFormList
	default:
		wireAPI, used = wire.ChatCompletions{}, wire.DeferredFormList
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
	return bodies, used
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

// wireToolsOf decodes the tools array into tool entries, unwrapping Gemini's
// functionDeclarations wrapper.
func wireToolsOf(t *testing.T, api wireName, raw json.RawMessage) []string {
	t.Helper()
	if len(raw) == 0 {
		return nil
	}
	if api != apiGemini {
		return elementsOf(t, raw)
	}
	var wrappers []struct {
		FunctionDeclarations []json.RawMessage `json:"functionDeclarations"`
	}
	if err := json.Unmarshal(raw, &wrappers); err != nil {
		t.Fatal(err)
	}
	if len(wrappers) == 0 {
		return nil
	}
	out := make([]string, len(wrappers[0].FunctionDeclarations))
	for i, decl := range wrappers[0].FunctionDeclarations {
		out[i] = string(decl)
	}
	return out
}

// TestToolSearchRequestOnlyGrowsAtItsEnd checks the tool loading part of
// GOALS.md O3 as the core builds the requests. The tool_search task is played
// as several Runs across instances and reloads. In every pair of consecutive
// requests the catalog is the same, and the loaded Tools are the earlier ones
// and those the Tool Results between the two list as loaded (checkToolLoading).
func TestToolSearchRequestOnlyGrowsAtItsEnd(t *testing.T) {
	_, sent := playAcross(t, memStore(), reftasks.ToolSearchTask(), playOptions{})
	requests := decodeRequests(t, sent)
	loads := 0
	for n := 1; n < len(requests); n++ {
		checkToolLoading(t, fmt.Sprintf("requests %d and %d", n, n+1), requests[n-1], requests[n])
		if len(loadsBetween(requests[n-1], requests[n])) > 0 {
			loads++
		}
	}
	if loads < 5 {
		t.Fatalf("only %d pairs with a load", loads)
	}
	t.Logf("%d request pairs, %d of them across a load", len(requests)-1, loads)
}

// TestWireRequestOnlyGrowsAtItsEnd checks O3 on the bytes the model bridge
// encodes, for every reference task, on each wire API and each form of deferred
// tools. Each task is played as in TestRequestOnlyGrowsAtItsEnd, and the
// model bridge encodes its requests. Between two consecutive requests of a pair:
//
//   - the instruction keeps its bytes;
//   - the Messages of the earlier request come first in the later one, byte for
//     byte, but for the cache marks, which move to the end by design;
//   - in the native form of deferred tools the tool list keeps its bytes. In
//     the list form (the form of openai-chat-completions) it changes in exactly
//     the pairs where a Tool loaded, and only by adding Tools.
//
// A task without a catalog never changes its tool list, in either form.
func TestWireRequestOnlyGrowsAtItsEnd(t *testing.T) {
	t.Parallel()
	wires := []struct {
		api                     wireName
		system, tools, messages string
	}{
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
			for _, wireAPI := range wires {
				for _, form := range []wire.DeferredForm{wire.DeferredFormNative, wire.DeferredFormList} {
					if (wireAPI.api == apiChat || wireAPI.api == apiGemini) && form == wire.DeferredFormNative {
						continue // Chat Completions and Gemini have no native form.
					}
					t.Run(string(wireAPI.api)+"/"+string(form), func(t *testing.T) {
						t.Parallel()
						bodies, used := wireBodies(t, wireAPI.api, form, requests)
						changed := 0
						for n := 1; n < len(bodies); n++ {
							prev, next := bodies[n-1], bodies[n]
							pair := fmt.Sprintf("requests %d and %d", n, n+1)
							if wireAPI.system != "" && !bytes.Equal(prev[wireAPI.system], next[wireAPI.system]) {
								t.Errorf("%s: the instruction changed", pair)
							}
							loaded := len(loadsBetween(requests[n-1], requests[n])) > 0
							same := bytes.Equal(prev[wireAPI.tools], next[wireAPI.tools])
							switch {
							case used == wire.DeferredFormNative && !same:
								t.Errorf("%s: the tool list changed in the native form\nbefore: %s\n after: %s", pair, prev[wireAPI.tools], next[wireAPI.tools])
							case used == wire.DeferredFormList && same == loaded:
								t.Errorf("%s: the tool list unchanged = %t, but a Tool loaded = %t", pair, same, loaded)
							}
							if !same {
								changed++
								before, after := wireToolsOf(t, wireAPI.api, prev[wireAPI.tools]), wireToolsOf(t, wireAPI.api, next[wireAPI.tools])
								for _, tool := range before {
									if !slices.Contains(after, tool) {
										t.Errorf("%s: a Tool left the list: %.100s", pair, tool)
									}
								}
							}
							before, after := elementsOf(t, prev[wireAPI.messages]), elementsOf(t, next[wireAPI.messages])
							if len(after) < len(before) || !slices.Equal(before, after[:len(before)]) {
								t.Errorf("%s: the Messages of the earlier request do not come first, byte for byte", pair)
							}
						}
						if task.Name == reftasks.ToolSearchName && used == wire.DeferredFormList && changed == 0 {
							t.Errorf("the list form never changed its tool list while Tools loaded")
						}
					})
				}
			}
		})
	}
}

// compactingToolSearch plays the tool_search task with an explicit compaction
// after Run 5, and returns the Session's ID, the store and the requests.
func compactingToolSearch(t *testing.T) (store.Store, string, []models.ModelRequest) {
	t.Helper()
	st := memStore()
	id, sent := playAcross(t, st, reftasks.ToolSearchTask(), playOptions{compactAfter: 5})
	return st, id, decodeRequests(t, sent)
}

// TestToolSearchRequestAcrossACompaction checks the other half of O3 for
// Tools that load: when the Session compacts, some of its Tools unload, and
// that is the one pair where the loaded Tools may lose some. Every other pair
// follows checkToolLoading. At the compaction the catalog is the same, the
// loaded Tools are fewer, and the Segment's read_segment may join the Tools.
func TestToolSearchRequestAcrossACompaction(t *testing.T) {
	ctx := context.Background()
	st, id, requests := compactingToolSearch(t)
	final, err := store.Open(ctx, st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(final.Compactions()) != 1 {
		t.Fatalf("%d compactions, want 1", len(final.Compactions()))
	}
	events, err := store.StoredEvents(ctx, st.Records, id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var unloaded []string
	for _, event := range events {
		if e, ok := event.(core.ToolUnloaded); ok {
			if e.Why != core.ToolUnloadedWhyCompaction {
				t.Errorf("%s unloaded for %q, want the compaction", e.ToolID, e.Why)
			}
			unloaded = append(unloaded, e.ToolID)
		}
	}
	if len(unloaded) == 0 {
		t.Fatal("the compaction unloaded nothing")
	}
	breaks := 0
	for n := 1; n < len(requests); n++ {
		prev, next := requests[n-1], requests[n]
		pair := fmt.Sprintf("requests %d and %d", n, n+1)
		if len(next.LoadedTools) >= len(prev.LoadedTools) && !slices.ContainsFunc(prev.LoadedTools, func(id string) bool { return !slices.Contains(next.LoadedTools, id) }) {
			checkToolLoading(t, pair, prev, next)
			continue
		}
		breaks++
		for _, id := range unloaded {
			if slices.Contains(next.LoadedTools, id) {
				t.Errorf("%s: %s is still loaded after the compaction unloaded it", pair, id)
			}
		}
		withoutSegment := func(request models.ModelRequest) map[string]string {
			catalog := catalogOf(t, request)
			delete(catalog, ref.ReadSegment)
			return catalog
		}
		if before, after := withoutSegment(prev), withoutSegment(next); fmt.Sprint(before) != fmt.Sprint(after) {
			t.Errorf("%s: the catalog changed at the compaction", pair)
		}
	}
	if breaks != 1 {
		t.Fatalf("%d pairs lose a loaded Tool, want the one at the compaction", breaks)
	}
	t.Logf("compaction unloaded %v", unloaded)
}

// TestSameRecordSameRequestAcrossLoadsAndUnloads checks O2 on the tool_search
// task, with a compaction after Run 5. At the end of every Run, the Session is
// inspected by the instance that ran it, by the other instance, and by a new
// Runner after a reload; the three build the same request. The Runs load Tools
// by name, by query and by listing a folded ToolSet, and the compaction unloads
// some, and every Run begins by resolving the ToolSets again.
func TestSameRecordSameRequestAcrossLoadsAndUnloads(t *testing.T) {
	ctx := context.Background()
	task := reftasks.ToolSearchTask()
	store := memStore()
	compared, loadedAtRun := 0, []int{}
	stages := []string{"a", "a", "b", "a"}
	runner := taskRunner(t, store, task, "a")
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: task.Name})
	if err != nil {
		t.Fatal(err)
	}
	for i, prompt := range task.Prompts {
		if i%len(stages) != 0 {
			if err := runner.Close(ctx); err != nil {
				t.Fatal(err)
			}
			runner = taskRunner(t, store, task, stages[i%len(stages)])
		}
		if result, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: prompt}); err != nil || result.Result.Status != core.RunStatusCompleted {
			t.Fatalf("Run %d: %v (%s)", i+1, err, result.Result.Status)
		}
		if i+1 == 5 {
			if _, err := runner.Compact(ctx, s.ID, compaction.CompactConfig{KeepMessages: 2}); err != nil {
				t.Fatal(err)
			}
		}
		live, err := runner.Inspect(ctx, s.ID, host.InspectConfig{})
		if err != nil {
			t.Fatal(err)
		}
		want := jsonOf(t, live.Request)
		loadedAtRun = append(loadedAtRun, len(live.Request.LoadedTools))
		for name, view := range map[string]*host.Runner{
			"the other instance":      taskRunner(t, store, task, "other"),
			"a new Runner (a reload)": taskRunner(t, store, task, runner.Instance()),
		} {
			report, err := view.Inspect(ctx, s.ID, host.InspectConfig{})
			if err != nil {
				t.Fatal(err)
			}
			if got := jsonOf(t, report.Request); !bytes.Equal(got, want) {
				t.Fatalf("Run %d: %s builds another request\n got: %.300s\nwant: %.300s", i+1, name, got, want)
			}
		}
		compared++
	}
	if compared != len(task.Prompts) {
		t.Fatalf("compared %d Runs of %d", compared, len(task.Prompts))
	}
	// Run 5 loads shop.address and the compaction after it unloads
	// carrier.track, which Run 2 loaded and no Run called, so the count does
	// not grow at Run 5; Run 6 loads carrier.track again.
	if loadedAtRun[4] != loadedAtRun[3] || loadedAtRun[5] != loadedAtRun[4]+1 {
		t.Errorf("loaded Tools at the end of each Run: %v; want the compaction to unload one, and Run 6 to load it again", loadedAtRun)
	}
	t.Logf("loaded Tools at the end of each Run: %v", loadedAtRun)
}
