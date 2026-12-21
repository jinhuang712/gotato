package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// runCollecting plays one Prompt and returns the ToolLoaded and ToolUnloaded
// Events of the Run.
func runCollecting(t *testing.T, agent *Session, text string) (loaded []ToolLoaded) {
	t.Helper()
	events, err := agent.Subscribe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = events.Close() }()
	if _, err := agent.Prompt(context.Background(), models.UserMessage(text)); err != nil {
		t.Fatal(err)
	}
	for {
		event, err := events.Next(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if e, ok := event.(ToolLoaded); ok {
			loaded = append(loaded, e)
		}
		if event.Kind() == EventKindRunEnded {
			return loaded
		}
	}
}

func TestSearchToolLoadsByNameAndKeepsTheCatalogSteady(t *testing.T) {
	t.Parallel()
	set, tools := ordersSet()
	model := &recordingModel{scripts: [][]models.ModelEvent{
		searchCall("s", map[string]any{"names": []string{"orders.lookup"}}),
		callTool("c", "orders.lookup"),
		finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithToolSet(set))
	loads := runCollecting(t, agent, "find order 7")

	if got := model.toolIDs(0); !slices.Equal(got, []string{models.SearchToolName}) {
		t.Fatalf("first request tools = %v, want only search_tools", got)
	}
	if got := model.toolIDs(1); !slices.Equal(got, []string{models.SearchToolName, "orders.lookup"}) {
		t.Fatalf("second request tools = %v", got)
	}
	// Only the loaded tool joined: the list grows at its end, leaving the base
	// tools prefix unchanged, and the request holds no other orders.* tool.
	if tools["lookup"].runs.Load() != 1 {
		t.Fatalf("the loaded tool ran %d times", tools["lookup"].runs.Load())
	}
	if text := textOfResult(resultOf(t, model, 1, "s")); text != "Loaded: orders.lookup." {
		t.Fatalf("search result = %q", text)
	}
	if len(loads) != 1 || loads[0].ToolID != "orders.lookup" || loads[0].Why != ToolLoadedWhyNames || loads[0].Number == 0 {
		t.Fatalf("tool_loaded = %+v", loads)
	}
	// The description is the catalog, and it is the same bytes while tools load.
	first := descriptionOf(model, 0, models.SearchToolName)
	for request := 1; request < 3; request++ {
		if got := descriptionOf(model, request, models.SearchToolName); got != first {
			t.Fatalf("the catalog changed at request %d:\n%q\n%q", request, first, got)
		}
	}
	for _, want := range []string{"orders — Order lookup and refunds", "orders.list_open, orders.lookup, orders.refund"} {
		if !strings.Contains(first, want) {
			t.Fatalf("catalog lacks %q:\n%s", want, first)
		}
	}
}

func TestSearchToolLoadsTheTopThreeOfAQueryAndListsFiveMore(t *testing.T) {
	t.Parallel()
	var tools []models.Tool
	for i := range 10 {
		tools = append(tools, &docTool{id: fmt.Sprintf("t%02d", i), description: "reads the ledger entry"})
	}
	tools = append(tools, &docTool{id: "other", description: "sends mail"})
	model := &recordingModel{scripts: [][]models.ModelEvent{
		searchCall("s", map[string]any{"queries": []string{"ledger"}}),
		finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithToolSet(&describedSet{name: "ops", tools: tools}))
	loads := runCollecting(t, agent, "go")

	text := textOfResult(resultOf(t, model, 1, "s"))
	want := "Loaded: ops.t00, ops.t01, ops.t02. Found but not loaded, so do not call them yet; call search_tools with these names first: ops.t03, ops.t04, ops.t05, ops.t06, ops.t07."
	if text != want {
		t.Fatalf("search result = %q, want %q", text, want)
	}
	if len(loads) != 3 || loads[0].Why != ToolLoadedWhyQuery {
		t.Fatalf("tool_loaded = %+v", loads)
	}
	if got := model.toolIDs(1); !slices.Equal(got, []string{models.SearchToolName, "ops.t00", "ops.t01", "ops.t02"}) {
		t.Fatalf("tools after the query = %v", got)
	}
}

func TestACallToAnUnloadedCatalogToolLoadsItAndDoesNotRunIt(t *testing.T) {
	t.Parallel()
	set, tools := ordersSet()
	model := &recordingModel{scripts: [][]models.ModelEvent{
		callTool("c1", "orders.refund"),
		callTool("c2", "orders.refund"),
		finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithToolSet(set))
	loads := runCollecting(t, agent, "refund it")

	result := resultOf(t, model, 1, "c1")
	if result.Status != models.ToolResultStatusFailed || result.Executed {
		t.Fatalf("result = %+v, want a failed result that did not run", result)
	}
	if want := "orders.refund was not loaded, so this call did not run. It is loaded now; call it again."; !strings.Contains(textOfResult(result), want) {
		t.Fatalf("result text = %q", textOfResult(result))
	}
	if len(loads) != 1 || loads[0].ToolID != "orders.refund" || loads[0].Why != ToolLoadedWhyCall {
		t.Fatalf("tool_loaded = %+v", loads)
	}
	if !slices.Contains(model.toolIDs(1), "orders.refund") {
		t.Fatalf("the tool is not offered after the call: %v", model.toolIDs(1))
	}
	// Calling it again runs it.
	if tools["refund"].runs.Load() != 1 {
		t.Fatalf("refund ran %d times, want once (the second call)", tools["refund"].runs.Load())
	}
	// A name no ToolSet carries is an unknown tool, and loads nothing.
	model2 := &recordingModel{scripts: [][]models.ModelEvent{callTool("c", "orders.nothing"), finalScript("done")}}
	agent2 := newSearchSession(t, model2, WithToolSet(set))
	if loads := runCollecting(t, agent2, "x"); len(loads) != 0 {
		t.Fatalf("an unknown tool loaded %+v", loads)
	}
	if text := resultOf(t, model2, 1, "c").SafeError; !strings.Contains(text, "unknown tool") {
		t.Fatalf("unknown tool result = %q", text)
	}
}

func TestTwoLoadsOfOneToolInABatchEmitOneFact(t *testing.T) {
	t.Parallel()
	set, _ := ordersSet()
	call := func(id string) models.ModelEvent {
		return models.ModelEvent{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: models.ToolCallID(id), ToolID: models.SearchToolName, Arguments: []byte(`{"names":["orders.lookup"]}`)}}
	}
	model := &recordingModel{scripts: [][]models.ModelEvent{
		{call("a"), call("b"), {Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls}},
		finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithToolSet(set))
	if loads := runCollecting(t, agent, "x"); len(loads) != 1 {
		t.Fatalf("tool_loaded = %+v, want one", loads)
	}
}

func TestTwoCallsToAnUnloadedToolInABatchLoadItOnce(t *testing.T) {
	t.Parallel()
	set, tools := ordersSet()
	model := &recordingModel{scripts: [][]models.ModelEvent{
		multiCallScript(models.ToolCall{ID: "a", ToolID: "orders.lookup", Arguments: []byte(`{}`)}, models.ToolCall{ID: "b", ToolID: "orders.lookup", Arguments: []byte(`{}`)}),
		finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithToolSet(set))
	if loads := runCollecting(t, agent, "x"); len(loads) != 1 || loads[0].ToolID != "orders.lookup" || loads[0].Why != ToolLoadedWhyCall {
		t.Fatalf("tool_loaded = %+v, want one load of orders.lookup by call", loads)
	}
	if tools["lookup"].runs.Load() != 0 {
		t.Fatalf("lookup ran %d times before it was loaded", tools["lookup"].runs.Load())
	}
	if got := model.toolIDs(1); !slices.Equal(got, []string{models.SearchToolName, "orders.lookup"}) {
		t.Fatalf("tools after the batch = %v", got)
	}
}

// multiCallScript is a Model reply that asks for every call at once.
func multiCallScript(calls ...models.ToolCall) []models.ModelEvent {
	out := make([]models.ModelEvent, 0, len(calls)+1)
	for i := range calls {
		out = append(out, models.ModelEvent{Kind: models.ModelEventKindToolCall, ToolCall: &calls[i]})
	}
	return append(out, models.ModelEvent{Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls})
}

// failingSearcher fails every query.
type failingSearcher struct{}

func (failingSearcher) Search(context.Context, string, []models.ToolSpec) ([]string, error) {
	return nil, errors.New("index down")
}

// A search_tools call that fails loads nothing, even the Tools it named.
func TestAFailedSearchLoadsNothing(t *testing.T) {
	t.Parallel()
	set, _ := ordersSet()
	model := &recordingModel{scripts: [][]models.ModelEvent{
		searchCall("s", map[string]any{"names": []string{"orders.lookup"}, "queries": []string{"refund"}}),
		finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithToolSet(set), WithToolSearcher(failingSearcher{}))
	if loads := runCollecting(t, agent, "x"); len(loads) != 0 {
		t.Fatalf("tool_loaded = %+v, want none", loads)
	}
	if result := resultOf(t, model, 1, "s"); result.Status != models.ToolResultStatusFailed || len(result.LoadedTools) != 0 {
		t.Fatalf("search result = %+v, want a failed result that loads nothing", result)
	}
	if got := model.toolIDs(1); !slices.Equal(got, []string{models.SearchToolName}) {
		t.Fatalf("tools after the failed search = %v", got)
	}
}

// stuckSearcher holds its first query, ignoring the context, until release.
type stuckSearcher struct {
	entered, release chan struct{}
	once             sync.Once
}

func (s *stuckSearcher) Search(_ context.Context, _ string, _ []models.ToolSpec) ([]string, error) {
	first := false
	s.once.Do(func() { first = true })
	if first {
		close(s.entered)
		<-s.release
	}
	return []string{"orders.refund"}, nil
}

// A search_tools call that outlives its canceled Run loads nothing: not in that
// Run, and not in the next.
func TestALateSearchCannotLoadIntoTheNextRun(t *testing.T) {
	t.Parallel()
	set, _ := ordersSet()
	searcher := &stuckSearcher{entered: make(chan struct{}), release: make(chan struct{})}
	model := &recordingModel{scripts: [][]models.ModelEvent{
		searchCall("s1", map[string]any{"queries": []string{"refund"}}),
		searchCall("s2", map[string]any{"names": []string{"orders.lookup"}}),
		finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithToolSet(set), WithToolSearcher(searcher))
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-searcher.entered; cancel() }()
	if _, err := agent.Prompt(ctx, models.UserMessage("one")); err == nil {
		t.Fatal("the canceled Run succeeded")
	}
	close(searcher.release)
	// The abandoned worker returns after the Run; give it the time to act on
	// the registry if it could.
	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) && slices.ContainsFunc(agent.tools.registry.candidates(), func(spec models.ToolSpec) bool { return spec.ID == "orders.refund" }) {
		time.Sleep(5 * time.Millisecond)
	}
	runCollecting(t, agent, "two")
	if ids := specIDs(agent.Tools()); slices.Contains(ids, "orders.refund") {
		t.Fatalf("tools = %v: the late search loaded orders.refund", ids)
	}
}

// failOnCall is a PostToolUse Extension that fails on one call.
type failOnCall struct{ id models.ToolCallID }

func (f failOnCall) After(_ context.Context, result models.ToolResult) (models.ToolResult, error) {
	if result.CallID == f.id {
		return result, errors.New("post hook down")
	}
	return result, nil
}

// A load whose Tool Result committed stays loaded when a later call of the same
// batch fails the Run: the Model was told the Tool is loaded.
func TestALoadSurvivesAFailureLaterInItsBatch(t *testing.T) {
	t.Parallel()
	set, _ := ordersSet()
	args, _ := json.Marshal(map[string]any{"names": []string{"orders.lookup"}})
	model := &recordingModel{scripts: [][]models.ModelEvent{
		multiCallScript(models.ToolCall{ID: "s", ToolID: models.SearchToolName, Arguments: args}, models.ToolCall{ID: "x", ToolID: "x", Arguments: []byte(`{}`)}),
		finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithToolSet(set), WithTools(&docTool{id: "x", effect: models.ToolEffectRead}), WithExtension(failOnCall{id: "x"}))
	events, err := agent.Subscribe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = events.Close() }()
	if _, err := agent.Prompt(context.Background(), models.UserMessage("one")); err == nil {
		t.Fatal("the Run with a failing PostToolUse succeeded")
	}
	var loads []string
	for {
		event, err := events.Next(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if e, ok := event.(ToolLoaded); ok {
			loads = append(loads, e.ToolID)
		}
		if event.Kind() == EventKindRunEnded {
			break
		}
	}
	if !slices.Equal(loads, []string{"orders.lookup"}) {
		t.Fatalf("tool_loaded = %v", loads)
	}
	runCollecting(t, agent, "two")
	if got := model.toolIDs(1); !slices.Contains(got, "orders.lookup") {
		t.Fatalf("the next Run offers %v, without the Tool the Model was told is loaded", got)
	}
}

func TestAFoldedToolSetShowsACountAndExpandsWithoutLoading(t *testing.T) {
	t.Parallel()
	set, _ := ordersSet()
	model := &recordingModel{scripts: [][]models.ModelEvent{
		searchCall("e", map[string]any{"toolset": "orders"}),
		searchCall("l", map[string]any{"names": []string{"orders.list_open"}}),
		finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithFoldedToolSet(set))
	loads := runCollecting(t, agent, "x")

	catalog := descriptionOf(model, 0, models.SearchToolName)
	if !strings.Contains(catalog, `orders — Order lookup and refunds (3 tools; pass toolset="orders" to list them)`) || strings.Contains(catalog, "orders.lookup") {
		t.Fatalf("folded catalog = %q", catalog)
	}
	expansion := textOfResult(resultOf(t, model, 1, "e"))
	for _, want := range []string{"orders has 3 tools:", "orders.lookup — Look up one order by its number", "orders.refund — Refund a payment for an order"} {
		if !strings.Contains(expansion, want) {
			t.Fatalf("expansion lacks %q:\n%s", want, expansion)
		}
	}
	// The expansion loaded nothing; the load by name did.
	if got := model.toolIDs(1); !slices.Equal(got, []string{models.SearchToolName}) {
		t.Fatalf("tools after the expansion = %v, want only search_tools", got)
	}
	if len(loads) != 1 || loads[0].ToolID != "orders.list_open" {
		t.Fatalf("tool_loaded = %+v", loads)
	}
	if got := descriptionOf(model, 2, models.SearchToolName); got != catalog {
		t.Fatalf("catalog changed after a load:\n%q\n%q", catalog, got)
	}
	// An unknown ToolSet is reported, not an error.
	if text := textOfResult(resultOf(t, model, 2, "l")); text != "Loaded: orders.list_open." {
		t.Fatalf("load result = %q", text)
	}
}

func TestAnActiveToolSetIsNeverInTheCatalog(t *testing.T) {
	t.Parallel()
	set, _ := ordersSet()
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("done")}}
	agent := newSearchSession(t, model, WithActiveToolSet(set))
	runCollecting(t, agent, "x")
	if got := model.toolIDs(0); !slices.Equal(got, []string{"orders.list_open", "orders.lookup", "orders.refund"}) {
		t.Fatalf("tools = %v, want every tool and no search_tools", got)
	}
}

func TestAToolSwitchedOffForTheSessionIsNeverIndexedOrLoaded(t *testing.T) {
	t.Parallel()
	set, tools := ordersSet()
	keep := func(id string) bool { return id != "orders.refund" }
	model := &recordingModel{scripts: [][]models.ModelEvent{
		searchCall("s", map[string]any{"names": []string{"orders.refund"}, "queries": []string{"refund payment"}}),
		callTool("c", "orders.refund"),
		finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithToolSet(set), WithToolFilter(keep))
	loads := runCollecting(t, agent, "x")

	if catalog := descriptionOf(model, 0, models.SearchToolName); strings.Contains(catalog, "refund") && strings.Contains(catalog, "orders.refund") {
		t.Fatalf("the catalog lists a switched-off tool: %s", catalog)
	}
	text := textOfResult(resultOf(t, model, 1, "s"))
	if !strings.Contains(text, "Not found: orders.refund.") || strings.Contains(text, "Loaded: orders.refund") {
		t.Fatalf("search result = %q", text)
	}
	if len(loads) != 0 || tools["refund"].runs.Load() != 0 {
		t.Fatalf("a switched-off tool was loaded (%+v) or ran", loads)
	}
	if text := resultOf(t, model, 2, "c").SafeError; !strings.Contains(text, "unknown tool") {
		t.Fatalf("call to a switched-off tool = %q", text)
	}
	// A Record that remembers the tool as loaded does not bring it back.
	restored := newSearchSession(t, &recordingModel{scripts: [][]models.ModelEvent{finalScript("x")}},
		WithToolSet(set), WithToolFilter(keep), WithTranscript(&loadedNames{names: []string{"orders.refund", "orders.lookup"}}))
	var ids []string
	for _, spec := range restored.tools.registry.visibleSpecs() {
		ids = append(ids, spec.ID)
	}
	if !slices.Equal(ids, []string{models.SearchToolName, "orders.lookup"}) {
		t.Fatalf("restored tools = %v", ids)
	}
}

// loadedNames is a Transcript that remembers loaded tools, as a record.Record does.
type loadedNames struct {
	memoryTranscript
	names []string
}

func (l *loadedNames) LoadedTools() []string { return l.names }

func (l *loadedNames) Capabilities() Capabilities { return Capabilities{Loaded: l} }

func TestEveryInstanceOffersTheSameToolsFromTheSameRecord(t *testing.T) {
	t.Parallel()
	build := func() models.ModelRequest {
		set, _ := ordersSet()
		other := &describedSet{name: "mail", tools: []models.Tool{&docTool{id: "send", description: "send mail"}}}
		agent := newSearchSession(t, &recordingModel{scripts: [][]models.ModelEvent{finalScript("x")}},
			WithToolSet(set), WithToolSet(other),
			// A name nothing carries, and a tool of an active ToolSet, are left out.
			WithActiveToolSet(&describedSet{name: "base", tools: []models.Tool{&docTool{id: "ping"}}}),
			WithTranscript(&loadedNames{names: []string{"orders.refund", "gone.tool", "base.ping", "mail.send", "orders.refund"}}))
		inspection, err := agent.InspectContext(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return inspection.Request
	}
	a, b := build(), build()
	left, _ := json.Marshal(a.Tools)
	right, _ := json.Marshal(b.Tools)
	if string(left) != string(right) {
		t.Fatalf("two instances built different tool lists:\n%s\n%s", left, right)
	}
	var ids []string
	for _, spec := range a.Tools {
		ids = append(ids, spec.ID)
	}
	if want := []string{"base.ping", models.SearchToolName, "orders.refund", "mail.send"}; !slices.Equal(ids, want) {
		t.Fatalf("tools = %v, want %v", ids, want)
	}
}

func TestACompactionNarrowsTheLoadedTools(t *testing.T) {
	t.Parallel()
	set, _ := ordersSet()
	transcript := &loadedNames{names: []string{"orders.lookup", "orders.refund"}}
	agent := newSearchSession(t, &recordingModel{scripts: [][]models.ModelEvent{finalScript("x")}}, WithToolSet(set), WithTranscript(transcript))
	if got := agent.tools.registry.loaded; !slices.Equal(got, []string{"orders.lookup", "orders.refund"}) {
		t.Fatalf("loaded = %v", got)
	}
	transcript.names = []string{"orders.refund"}
	_ = agent.syncLoadedTools()
	var ids []string
	for _, spec := range agent.tools.registry.visibleSpecs() {
		ids = append(ids, spec.ID)
	}
	if !slices.Equal(ids, []string{models.SearchToolName, "orders.refund"}) {
		t.Fatalf("tools after the sync = %v", ids)
	}
}

type dynamicTestSource struct{ tools []models.Tool }

func (s *dynamicTestSource) Tools(context.Context) ([]models.Tool, error) {
	return slices.Clone(s.tools), nil
}

// TestLoadedAndSourceToolsAppendWithoutShiftingBasePrefix checks that loading a
// catalog tool whose ID sorts before base tools, or adding a ToolSource tool,
// appends after the base prefix so earlier tool schemas stay byte-identical.
func TestLoadedAndSourceToolsAppendWithoutShiftingBasePrefix(t *testing.T) {
	t.Parallel()
	source := &dynamicTestSource{tools: []models.Tool{&docTool{id: "read_result"}}}
	catalog := &describedSet{name: "aaa", tools: []models.Tool{
		&docTool{id: "zeta", description: "z tool"},
		&docTool{id: "alpha", description: "a tool"},
	}}
	model := &recordingModel{scripts: [][]models.ModelEvent{
		searchCall("s1", map[string]any{"names": []string{"aaa.zeta"}}),
		searchCall("s2", map[string]any{"names": []string{"aaa.alpha"}}),
		finalScript("done"),
	}}
	agent := newSearchSession(t, model,
		WithTools(&docTool{id: "write"}, &docTool{id: "bash"}),
		WithToolSource(source),
		WithToolSet(catalog),
	)
	_ = runCollecting(t, agent, "go")

	if got, want := model.toolIDs(0), []string{"bash", models.SearchToolName, "write", "read_result"}; !slices.Equal(got, want) {
		t.Fatalf("turn 1 tools = %v, want %v", got, want)
	}
	if got, want := model.toolIDs(1), []string{"bash", models.SearchToolName, "write", "read_result", "aaa.zeta"}; !slices.Equal(got, want) {
		t.Fatalf("turn 2 tools = %v, want %v", got, want)
	}
	if got, want := model.toolIDs(2), []string{"bash", models.SearchToolName, "write", "read_result", "aaa.zeta", "aaa.alpha"}; !slices.Equal(got, want) {
		t.Fatalf("turn 3 tools = %v, want %v", got, want)
	}

	source.tools = append(source.tools, &docTool{id: "read_segment"})
	model.scripts = append(model.scripts, finalScript("again"))
	_ = runCollecting(t, agent, "again")
	if got, want := model.toolIDs(3), []string{"bash", models.SearchToolName, "write", "read_result", "read_segment", "aaa.zeta", "aaa.alpha"}; !slices.Equal(got, want) {
		t.Fatalf("turn 4 tools after ToolSource growth = %v, want %v", got, want)
	}
}

type reverseSearcher struct{ queries []string }

func (r *reverseSearcher) Search(_ context.Context, query string, tools []models.ToolSpec) ([]string, error) {
	r.queries = append(r.queries, query)
	ids := make([]string, 0, len(tools))
	for _, spec := range tools {
		ids = append(ids, spec.ID)
	}
	slices.Reverse(ids)
	return append(ids, "not.a.candidate"), nil
}

func TestACustomToolSearcherDecidesWhatLoads(t *testing.T) {
	t.Parallel()
	set, _ := ordersSet()
	searcher := &reverseSearcher{}
	model := &recordingModel{scripts: [][]models.ModelEvent{
		searchCall("s", map[string]any{"queries": []string{"anything"}}),
		finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithToolSet(set), WithToolSearcher(searcher))
	runCollecting(t, agent, "x")
	if !slices.Equal(searcher.queries, []string{"anything"}) {
		t.Fatalf("queries = %v", searcher.queries)
	}
	if text := textOfResult(resultOf(t, model, 1, "s")); text != "Loaded: orders.refund, orders.lookup, orders.list_open." {
		t.Fatalf("search result = %q (the custom order, without the unknown ID)", text)
	}
	if _, err := NewSession(context.Background(), WithModel(model), WithToolSearcher(nil)); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("nil searcher = %v", err)
	}
}

func TestBM25RanksTheBestMatchFirst(t *testing.T) {
	t.Parallel()
	specs := []models.ToolSpec{
		{ID: "mail.send", Description: "Send an email message to a recipient"},
		{ID: "orders.refund", Description: "Refund a payment for an order"},
		{ID: "orders.lookup", Description: "Look up one order by its number"},
		{ID: "files.read", Description: "Read a file from disk"},
	}
	rank := func(query string) []string {
		ids, err := bm25Searcher{}.Search(context.Background(), query, specs)
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}
	if got := rank("refund a payment"); len(got) == 0 || got[0] != "orders.refund" {
		t.Errorf("refund a payment = %v", got)
	}
	if got := rank("email"); !slices.Equal(got, []string{"mail.send"}) {
		t.Errorf("email = %v", got)
	}
	// A term in the ID outweighs the same term in a description.
	if got := rank("order"); len(got) < 2 || got[0] == "mail.send" {
		t.Errorf("order = %v", got)
	}
	if got := rank("lookup"); len(got) == 0 || got[0] != "orders.lookup" {
		t.Errorf("lookup = %v", got)
	}
	if got := rank("zebra"); len(got) != 0 {
		t.Errorf("zebra = %v, want no match", got)
	}
	if got := rank("   "); len(got) != 0 {
		t.Errorf("a blank query = %v", got)
	}
	// The same input ranks the same way every time.
	if a, b := rank("order payment"), rank("order payment"); !slices.Equal(a, b) {
		t.Errorf("rank is not deterministic: %v %v", a, b)
	}
}

// requestModel keeps every whole ModelRequest it is sent.
type requestModel struct {
	mu       sync.Mutex
	scripts  [][]models.ModelEvent
	requests []models.ModelRequest
}

func (m *requestModel) Stream(_ context.Context, request models.ModelRequest) (models.ModelStream, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	index := len(m.requests)
	m.requests = append(m.requests, request)
	return &testStream{events: m.scripts[index]}, nil
}

// Config states nothing: no window, no retention, no sampling.
func (m *requestModel) Config() models.ModelConfig { return models.ModelConfig{} }

func TestTheRequestNamesTheLoadedAndTheUnloadedCatalogTools(t *testing.T) {
	t.Parallel()
	set, _ := ordersSet()
	model := &requestModel{scripts: [][]models.ModelEvent{
		searchCall("s", map[string]any{"names": []string{"orders.lookup"}}),
		finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithToolSet(set))
	runCollecting(t, agent, "find order 7")

	first, second := model.requests[0], model.requests[1]
	if len(first.LoadedTools) != 0 || !slices.Equal(unloadedIDs(first), []string{"orders.list_open", "orders.lookup", "orders.refund"}) {
		t.Fatalf("first request: loaded %v, unloaded %v", first.LoadedTools, unloadedIDs(first))
	}
	if !slices.Equal(second.LoadedTools, []string{"orders.lookup"}) || !slices.Equal(unloadedIDs(second), []string{"orders.list_open", "orders.refund"}) {
		t.Fatalf("second request: loaded %v, unloaded %v", second.LoadedTools, unloadedIDs(second))
	}
	// The load is on the Tool Result that made it, for a client to show.
	var found bool
	for _, message := range second.Messages {
		if message.ToolResult != nil && slices.Equal(message.ToolResult.LoadedTools, []string{"orders.lookup"}) {
			found = true
		}
	}
	if !found {
		t.Fatalf("the search_tools result does not list the load: %+v", second.Messages)
	}
}

func unloadedIDs(request models.ModelRequest) []string {
	var ids []string
	for _, spec := range request.UnloadedTools {
		ids = append(ids, spec.ID)
	}
	return ids
}

// While a ToolSet is unavailable, the Model reads that it is: a call to its
// loaded Tool, a search for it by name and a listing of the ToolSet all say so,
// and search_tools stays offered.
func TestTheModelReadsThatAToolSetIsUnavailable(t *testing.T) {
	t.Parallel()
	set := &stubToolSet{name: "files", tools: []models.Tool{&docTool{id: "read"}}}
	model := &recordingModel{scripts: [][]models.ModelEvent{
		searchCall("c1", map[string]any{"names": []string{"files.read"}}), finalScript("one"),
		callTool("c2", "files.read"),
		searchCall("c3", map[string]any{"names": []string{"files.read"}}),
		searchCall("c4", map[string]any{"toolset": "files"}),
		finalScript("two"),
	}}
	agent := newSearchSession(t, model, WithToolSet(set))
	runCollecting(t, agent, "one")
	set.err = errors.New("down")
	runCollecting(t, agent, "two")

	if !slices.Contains(model.toolIDs(2), models.SearchToolName) {
		t.Fatalf("tools = %v, want search_tools while files is unavailable", model.toolIDs(2))
	}
	call := resultOf(t, model, 3, "c2")
	if want := `tool_resolution_failure: tool "files.read" is in ToolSet "files", which is unavailable now; try again in a later Run`; call.SafeError != want {
		t.Fatalf("call result = %q, want %q", call.SafeError, want)
	}
	if text := textOfResult(resultOf(t, model, 4, "c3")); text != "Unavailable now, its ToolSet is unavailable; try again in a later Run: files.read." {
		t.Fatalf("search by name = %q", text)
	}
	if text := textOfResult(resultOf(t, model, 5, "c4")); text != "files is unavailable now; try again in a later Run." {
		t.Fatalf("toolset listing = %q", text)
	}
}

// A search by name for a Tool the Model already sees, a root Tool or one of an
// active ToolSet, says it is available, not that it was not found.
func TestASearchForAVisibleToolSaysItIsAvailable(t *testing.T) {
	t.Parallel()
	files := &stubToolSet{name: "files", tools: []models.Tool{&docTool{id: "read"}}}
	act := &stubToolSet{name: "act", tools: []models.Tool{&docTool{id: "x"}}}
	model := &recordingModel{scripts: [][]models.ModelEvent{
		searchCall("c1", map[string]any{"names": []string{"root1", "act.x"}}), finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithToolSet(files), WithActiveToolSet(act), WithTools(&docTool{id: "root1"}))
	runCollecting(t, agent, "go")
	if text := textOfResult(resultOf(t, model, 1, "c1")); text != "Already available: root1, act.x." {
		t.Fatalf("search = %q", text)
	}
}
