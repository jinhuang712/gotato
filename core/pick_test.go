package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// multiCallScript is a Model reply that asks for every call at once.
func multiCallScript(calls ...models.ToolCall) []models.ModelEvent {
	out := make([]models.ModelEvent, 0, len(calls)+1)
	for i := range calls {
		out = append(out, models.ModelEvent{Kind: models.ModelEventKindToolCall, ToolCall: &calls[i]})
	}
	return append(out, models.ModelEvent{Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls})
}

type dynamicTestSource struct{ tools []models.Tool }

func (s *dynamicTestSource) Tools(context.Context) ([]models.Tool, error) {
	return slices.Clone(s.tools), nil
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

// play plays one Prompt to its end.
func play(t *testing.T, agent *Session, text string) {
	t.Helper()
	if _, err := agent.Prompt(context.Background(), models.UserMessage(text)); err != nil {
		t.Fatal(err)
	}
}

// pickFor is a reply that calls pick with query.
func pickFor(id, query string) []models.ModelEvent {
	return searchCall(id, map[string]any{"query": query})
}

// through is a reply that reaches a Tool through call, written as arguments.
func through(id, arguments string) []models.ModelEvent {
	return multiCallScript(models.ToolCall{ID: models.ToolCallID(id), ToolID: models.CallToolName, Arguments: []byte(arguments)})
}

// The Model finds a Tool and runs it, and the Tool list of every request is the
// same bytes.
func TestAToolIsPickedAndCalledWhileTheToolListStaysTheSame(t *testing.T) {
	t.Parallel()
	set, tools := ordersSet()
	model := &recordingModel{scripts: [][]models.ModelEvent{
		pickFor("p", "refund a payment"),
		through("c", `{"name":"orders.refund","parameters":{}}`),
		finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithToolSet(set), WithTools(&docTool{id: "bash"}))
	play(t, agent, "refund order 7")

	if got := textOfResult(resultOf(t, model, 1, "p")); !strings.HasPrefix(got, `{"name":"orders.refund","description":"Refund a payment for an order"`) {
		t.Errorf("pick found %q, want the definition of the refund first", got)
	}
	if result := resultOf(t, model, 2, "c"); result.Status != models.ToolResultStatusOK || tools["refund"].runs.Load() != 1 {
		t.Errorf("the call came to %+v, and the tool ran %d times", result, tools["refund"].runs.Load())
	}
	first, _ := json.Marshal(model.offered[0])
	for request := range model.offered {
		if got := model.toolIDs(request); !slices.Equal(got, []string{"bash", models.CallToolName, models.PickToolName}) {
			t.Errorf("request %d declares %v", request, got)
		}
		if sent, _ := json.Marshal(model.offered[request]); !bytes.Equal(sent, first) {
			t.Errorf("request %d has another tool list:\n%s\n%s", request, first, sent)
		}
	}
}

func TestPickAnswersNamesGroupsAndWords(t *testing.T) {
	t.Parallel()
	var entries []models.Tool
	for i := range 10 {
		entries = append(entries, &docTool{id: fmt.Sprintf("t%02d", i), description: "reads the ledger entry"})
	}
	cases := []struct{ query, want string }{
		{"orders.lookup", `{"name":"orders.lookup","description":"Look up one order by its number","parameters":`},
		{"orders.lookup, orders.refund", `{"name":"orders.refund"`},
		{"orders", "orders has 3 tools:\norders.list_open — List the open orders of a customer\n"},
		{"ledger", "More matches, by name:\nops.t03 — reads the ledger entry\nops.t04 — reads the ledger entry\nops.t05 — reads the ledger entry\nops.t06 — reads the ledger entry\nops.t07 — reads the ledger entry"},
		{"bash", "bash is in your list of tools: call it by its name."},
		{"files", "files is unavailable now; try again in a later Run."},
		{"files.read", "files.read is in files, which is unavailable now; try again in a later Run."},
		{"zebra", "Nothing matches: zebra."},
	}
	for _, c := range cases {
		t.Run(c.query, func(t *testing.T) {
			t.Parallel()
			// A stubToolSet counts its calls, so each Session has its own.
			set, _ := ordersSet()
			ledger := &describedSet{name: "ops", tools: entries}
			down := &stubToolSet{name: "files", err: errors.New("down")}
			model := &recordingModel{scripts: [][]models.ModelEvent{pickFor("p", c.query), finalScript("done")}}
			play(t, newSearchSession(t, model, WithToolSet(set), WithFoldedToolSet(ledger), WithToolSet(down), WithTools(&docTool{id: "bash"})), "go")
			if got := textOfResult(resultOf(t, model, 1, "p")); !strings.Contains(got, c.want) {
				t.Errorf("pick %q = %q, want %q in it", c.query, got, c.want)
			}
		})
	}
}

// The description of pick shows a listed ToolSet with its Tools, and a folded
// one with how many it has.
func TestPickDescribesTheToolSetsBehindIt(t *testing.T) {
	t.Parallel()
	set, _ := ordersSet()
	folded := &describedSet{name: "mail", description: "Mail", tools: []models.Tool{&docTool{id: "send"}}}
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("done")}}
	play(t, newSearchSession(t, model, WithToolSet(set), WithFoldedToolSet(folded)), "go")
	got := descriptionOf(model, 0, models.PickToolName)
	for _, want := range []string{pickText, "orders — Order lookup and refunds\n  orders.list_open, orders.lookup, orders.refund", `mail — Mail (1 tools; query "mail" to list them)`} {
		if !strings.Contains(got, want) {
			t.Errorf("the description lacks %q:\n%s", want, got)
		}
	}
}

func TestAnActiveToolSetNeedsNoPick(t *testing.T) {
	t.Parallel()
	set, _ := ordersSet()
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("done")}}
	play(t, newSearchSession(t, model, WithActiveToolSet(set)), "x")
	if got := model.toolIDs(0); !slices.Equal(got, []string{"orders.list_open", "orders.lookup", "orders.refund"}) {
		t.Fatalf("tools = %v, want every tool, and neither pick nor call", got)
	}
}

// The Tools of a WithPickSource come and go between Turns, and no request
// changes its Tool list for them.
func TestAPickSourceMayChangeBetweenTurns(t *testing.T) {
	t.Parallel()
	source := &dynamicTestSource{}
	model := &recordingModel{scripts: [][]models.ModelEvent{
		finalScript("one"),
		through("c", `{"name":"crm.find","parameters":{}}`), finalScript("two"),
		through("gone", `{"name":"crm.find","parameters":{}}`), finalScript("three"),
	}}
	agent := newSearchSession(t, model, WithPickSource(source))
	play(t, agent, "one")
	find := &docTool{id: "crm.find", description: "Find a customer"}
	source.tools = []models.Tool{find}
	play(t, agent, "two")
	source.tools = nil
	play(t, agent, "three")
	if find.runs.Load() != 1 {
		t.Errorf("the added tool ran %d times, want once", find.runs.Load())
	}
	if got := resultOf(t, model, 4, "gone").SafeError; !strings.Contains(got, `unknown tool "crm.find"`) || !strings.Contains(got, "find others with pick") {
		t.Errorf("the call of a tool that is gone = %q", got)
	}
	for request := range model.offered {
		if got := model.toolIDs(request); !slices.Equal(got, []string{models.CallToolName, models.PickToolName}) {
			t.Errorf("request %d declares %v", request, got)
		}
	}
	if _, err := NewSession(context.Background(), WithModel(model), WithPickSource(nil)); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Errorf("a nil source = %v", err)
	}
}

// A Tool the filter switched off or the Effect cap hides is not found and does
// not run, by whatever way the Model asks.
func TestAToolTheSessionMayNotUseIsNeitherFoundNorRun(t *testing.T) {
	t.Parallel()
	for name, option := range map[string]SessionOption{
		"filter": WithToolFilter(func(id string) bool { return id != "orders.refund" }),
		"cap":    WithMaxEffect(models.ToolEffectRead),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			set, tools := ordersSet()
			model := &recordingModel{scripts: [][]models.ModelEvent{
				pickFor("p", "refund payment"), pickFor("n", "orders.refund"),
				through("c", `{"name":"orders.refund","parameters":{}}`), callTool("d", "orders.refund"),
				finalScript("done"),
			}}
			play(t, newSearchSession(t, model, WithToolSet(set), option), "x")
			for request, call := range map[int]string{1: "p", 2: "n"} {
				if got := textOfResult(resultOf(t, model, request, call)); strings.Contains(got, `"name":"orders.refund"`) {
					t.Errorf("%s found it: %s", call, got)
				}
			}
			if resultOf(t, model, 3, "c").Executed || resultOf(t, model, 4, "d").Executed || tools["refund"].runs.Load() != 0 {
				t.Error("the tool ran")
			}
			if strings.Contains(descriptionOf(model, 0, models.PickToolName), "orders.refund") {
				t.Error("the description of pick names it")
			}
		})
	}
}

// failingSearcher fails every query.
type failingSearcher struct{}

func (failingSearcher) Search(context.Context, string, []models.ToolSpec) ([]string, error) {
	return nil, errors.New("index down")
}

func TestASearchOfTheProgramsOwnRanks(t *testing.T) {
	t.Parallel()
	set, _ := ordersSet()
	searcher := &reverseSearcher{}
	model := &recordingModel{scripts: [][]models.ModelEvent{pickFor("p", "anything"), finalScript("done")}}
	play(t, newSearchSession(t, model, WithToolSet(set), WithToolSearcher(searcher)), "x")
	text := textOfResult(resultOf(t, model, 1, "p"))
	if !slices.Equal(searcher.queries, []string{"anything"}) || !strings.HasPrefix(text, `{"name":"orders.refund"`) || strings.Contains(text, "not.a.candidate") {
		t.Errorf("queries %v gave %q", searcher.queries, text)
	}
	failing := &recordingModel{scripts: [][]models.ModelEvent{pickFor("p", "anything"), finalScript("done")}}
	play(t, newSearchSession(t, failing, WithToolSet(set), WithToolSearcher(failingSearcher{})), "x")
	if result := resultOf(t, failing, 1, "p"); result.Status != models.ToolResultStatusFailed {
		t.Errorf("a search that fails came to %+v", result)
	}
	if _, err := NewSession(context.Background(), WithModel(model), WithToolSearcher(nil)); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Errorf("a nil searcher = %v", err)
	}
}

// A Tool of a ToolSource sorts after the Session's own Tools, pick and call,
// so adding one leaves the definitions before it the same bytes.
func TestSourceToolsAppendWithoutShiftingBasePrefix(t *testing.T) {
	t.Parallel()
	source := &dynamicTestSource{tools: []models.Tool{&docTool{id: "read_result"}}}
	set, _ := ordersSet()
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("one"), finalScript("two")}}
	agent := newSearchSession(t, model, WithTools(&docTool{id: "write"}, &docTool{id: "bash"}), WithToolSource(source), WithToolSet(set))
	play(t, agent, "one")
	source.tools = append(source.tools, &docTool{id: "read_segment"})
	play(t, agent, "two")
	base := []string{"bash", models.CallToolName, models.PickToolName, "write", "read_result"}
	if got := model.toolIDs(0); !slices.Equal(got, base) {
		t.Fatalf("turn 1 tools = %v, want %v", got, base)
	}
	if got, want := model.toolIDs(1), append(base, "read_segment"); !slices.Equal(got, want) {
		t.Fatalf("turn 2 tools = %v, want %v", got, want)
	}
}

// While a ToolSet is unavailable, the Model reads that it is: a call to its
// Tool, a pick by name and a listing of the ToolSet all say so, and pick and
// call stay offered.
func TestTheModelReadsThatAToolSetIsUnavailable(t *testing.T) {
	t.Parallel()
	set := &stubToolSet{name: "files", tools: []models.Tool{&docTool{id: "read"}}}
	model := &recordingModel{scripts: [][]models.ModelEvent{
		finalScript("one"),
		callTool("c2", "files.read"),
		through("t", `{"name":"files.read","parameters":{}}`),
		pickFor("c3", "files.read"),
		pickFor("c4", "files"),
		finalScript("two"),
	}}
	agent := newSearchSession(t, model, WithToolSet(set))
	play(t, agent, "one")
	set.err = errors.New("down")
	play(t, agent, "two")

	if got := model.toolIDs(1); !slices.Equal(got, []string{models.CallToolName, models.PickToolName}) {
		t.Fatalf("tools = %v, want pick and call while files is unavailable", got)
	}
	want := `tool_resolution_failure: tool "files.read" is in ToolSet "files", which is unavailable now; try again in a later Run`
	for request, id := range map[int]string{2: "c2", 3: "t"} {
		if got := resultOf(t, model, request, id).SafeError; got != want {
			t.Fatalf("call %s = %q, want %q", id, got, want)
		}
	}
	if text := textOfResult(resultOf(t, model, 4, "c3")); text != "files.read is in files, which is unavailable now; try again in a later Run." {
		t.Fatalf("pick by name = %q", text)
	}
	if text := textOfResult(resultOf(t, model, 5, "c4")); text != "files is unavailable now; try again in a later Run." {
		t.Fatalf("listing of the ToolSet = %q", text)
	}
}

// A pick by name for a Tool the Model already sees, a root Tool or one of an
// active ToolSet, says it is in the list, not that it was not found.
func TestAPickOfADeclaredToolSaysItIsInTheList(t *testing.T) {
	t.Parallel()
	files := &stubToolSet{name: "files", tools: []models.Tool{&docTool{id: "read"}}}
	act := &stubToolSet{name: "act", tools: []models.Tool{&docTool{id: "x"}}}
	model := &recordingModel{scripts: [][]models.ModelEvent{
		pickFor("c1", "root1, act.x"), pickFor("c2", "files.read act.x"), finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithToolSet(files), WithActiveToolSet(act), WithTools(&docTool{id: "root1"}))
	play(t, agent, "go")
	if text := textOfResult(resultOf(t, model, 1, "c1")); text != "root1, act.x are in your list of tools: call them by their names." {
		t.Errorf("pick = %q", text)
	}
	mixed := textOfResult(resultOf(t, model, 2, "c2"))
	if !strings.HasPrefix(mixed, `{"name":"files.read"`) || !strings.HasSuffix(mixed, "\nact.x is in your list of tools: call it by its name.") {
		t.Errorf("pick of both kinds = %q", mixed)
	}
}
