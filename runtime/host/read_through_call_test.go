package host_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// callWith is a call of tool under the ID id.
func callWith(t *testing.T, id models.ToolCallID, tool string, arguments any) models.ToolCall {
	t.Helper()
	raw, err := json.Marshal(arguments)
	if err != nil {
		t.Fatal(err)
	}
	return models.ToolCall{ID: id, ToolID: tool, Arguments: raw}
}

// shownIn is the first call that text shows the model after mark, made under the
// ID id exactly as it is written there.
func shownIn(t *testing.T, id models.ToolCallID, text, mark string) models.ToolCall {
	t.Helper()
	_, after, marked := strings.Cut(text, mark)
	_, shown, found := strings.Cut(after, models.CallToolName+" {")
	var arguments json.RawMessage
	if err := json.NewDecoder(strings.NewReader("{" + shown)).Decode(&arguments); err != nil || !marked || !found {
		t.Errorf("%s: no call after %q: %v, in %.400q", id, mark, err, text)
	}
	return models.ToolCall{ID: id, ToolID: models.CallToolName, Arguments: arguments}
}

// answered is the text of the result of the call id in a request.
func answered(request models.ModelRequest, id models.ToolCallID) string {
	return models.TextOf(resultsOf(request)[id])
}

// stepsModel answers each request with the next step, and "ok" after the last.
func stepsModel(steps ...func(models.ModelRequest) testkit.Script) *testkit.FuncModel {
	next := 0
	return testkit.NewFuncModel(func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
		if next == len(steps) {
			return testkit.Text("ok"), nil
		}
		next++
		return steps[next-1](request), nil
	})
}

// says is a step that answers with text whatever the request holds.
func says(text string) func(models.ModelRequest) testkit.Script {
	return func(models.ModelRequest) testkit.Script { return testkit.Text(text) }
}

// exportRows is a result of 20 rows of about 5,000 bytes, 6 to a page.
func exportRows() string {
	var rows strings.Builder
	for i := range 20 {
		fmt.Fprintf(&rows, "row-%03d %s\n", i, strings.Repeat("x", 4990))
	}
	return rows.String()
}

// pickAgent has one Tool it declares and one behind call.
func pickAgent(model models.Model) profile.AgentProfile {
	return profile.AgentProfile{
		Name: "a", Model: model,
		Tools:       []models.Tool{testkit.NewFakeTool("export", exportRows())},
		PickSources: []core.ToolSource{toolList{testkit.NewFakeTool("lookup", "found")}},
	}
}

// checkDeclared fails unless every request declares the Tools want, in that order
// and in the same bytes, and no message of one shows a read tool as declared.
func checkDeclared(t *testing.T, requests []models.ModelRequest, want ...string) {
	t.Helper()
	first, _ := json.Marshal(requests[0].Tools)
	for i, request := range requests {
		if got := toolIDsOf(request); !slices.Equal(got, want) {
			t.Errorf("request %d declares %q, want %q", i+1, got, want)
		}
		if tools, _ := json.Marshal(request.Tools); !bytes.Equal(tools, first) {
			t.Errorf("request %d declares its tools in other bytes than the first", i+1)
		}
		for _, message := range request.Messages {
			if text := models.TextOf(message); strings.Contains(text, "read_result(") || strings.Contains(text, "read_segment(") {
				t.Errorf("request %d names a read tool the model cannot call so: %.600q", i+1, text)
			}
		}
	}
}

// checkKept fails unless next holds the whole of prev before its own messages.
func checkKept(t *testing.T, step int, prev, next models.ModelRequest) {
	t.Helper()
	before, _ := json.Marshal(prev.Messages)
	after, _ := json.Marshal(next.Messages[:min(len(prev.Messages), len(next.Messages))])
	if !bytes.Equal(before, after) || prev.SystemInstructions != next.SystemInstructions {
		t.Errorf("request %d changed what request %d sent", step+1, step)
	}
}

func mustCompactRun(t *testing.T, runner *host.Runner, id string, config compaction.CompactConfig) compaction.Result {
	t.Helper()
	result, err := runner.Compact(context.Background(), id, config)
	if err != nil || !result.Replaced {
		t.Fatalf("compact = %+v, %v", result, err)
	}
	return result
}

// An Agent with PickSources reads a spilled result back with the calls it is
// shown: the preview's, each page's for the next, on another Runner too, and
// after a compaction took the result out of sight. Each reads the original, and
// no request declares the tools or changes the one before it.
func TestASpilledResultIsReadThroughCall(t *testing.T) {
	t.Parallel()
	model := stepsModel(
		func(models.ModelRequest) testkit.Script {
			return testkit.ToolCalls(callWith(t, "big-1", "export", struct{}{}))
		},
		func(request models.ModelRequest) testkit.Script {
			return testkit.ToolCalls(shownIn(t, "page-1", answered(request, "big-1"), "Read it page by page with "))
		},
		func(request models.ModelRequest) testkit.Script {
			return testkit.ToolCalls(shownIn(t, "page-2", answered(request, "page-1"), "\nMore: "))
		},
		says("exported"),
		func(request models.ModelRequest) testkit.Script {
			return testkit.ToolCalls(shownIn(t, "page-3", answered(request, "page-2"), "\nMore: "))
		},
		says("read"),
		func(request models.ModelRequest) testkit.Script {
			return testkit.ToolCalls(
				shownIn(t, "calls", models.TextOf(request.Messages[0]), "stands for: "),
				callWith(t, "page-4", models.CallToolName, map[string]any{"name": "read_result", "parameters": map[string]any{"ref": "result:big-1", "page": 4}}),
			)
		},
	)
	runner, st := newRunner(t, pickAgent(model))
	first, err := runner.Run(context.Background(), host.RunRequest{Prompt: "export the orders"})
	if err != nil {
		t.Fatal(err)
	}
	id := first.SessionID
	other, err := host.New(host.Config{Store: st, Profiles: registry(t, pickAgent(model)), DefaultAgent: "a"})
	if err != nil {
		t.Fatal(err)
	}
	here, _ := inspectJSON(t, runner, id)
	if there, _ := inspectJSON(t, other, id); there != here {
		t.Errorf("another Runner builds another request:\n%.600s\nwant\n%.600s", there, here)
	}
	runOn(t, other, id, "read on")
	mustCompactRun(t, other, id, compaction.CompactConfig{})
	runOn(t, other, id, "and the end?")

	requests := model.Requests()
	if len(requests) != 8 {
		t.Fatalf("the model was sent %d requests, want 8", len(requests))
	}
	checkDeclared(t, requests, "call", "pick", "export")
	for i, next := range requests[1:6] {
		checkKept(t, i+1, requests[i], next)
	}
	for _, c := range []struct {
		request     int
		call        models.ToolCallID
		holds, past string
	}{
		{5, "big-1", "[Result cut: ", "row-005 "},
		{5, "page-1", "row-005 ", "row-006 "},
		{5, "page-2", "row-011 ", "row-012 "},
		{5, "page-3", "row-017 ", "row-018 "},
		{7, "calls", "[result:big-1]", "row-000 "},
		{7, "page-4", "row-019 ", "row-017 "},
	} {
		if got := answered(requests[c.request], c.call); !strings.Contains(got, c.holds) || strings.Contains(got, c.past) {
			t.Errorf("%s = %d bytes, %.200q; want %q in it and not %q", c.call, len(got), got, c.holds, c.past)
		}
	}
	if resultsOf(requests[7])["big-1"].ToolResult != nil {
		t.Error("the compaction kept the spilled result, so page 4 shows nothing of reading one it closed")
	}
}

// The calls a Segment shows, and those of the merged Segment that takes its
// place, read the originals. The tools stay as declared from the first request
// on, and another Runner builds the same request from the store.
func TestSegmentsAreReadThroughCall(t *testing.T) {
	t.Parallel()
	model := stepsModel(
		func(models.ModelRequest) testkit.Script { return callOf("lookup") }, says("opened"),
		says("second"),
		func(request models.ModelRequest) testkit.Script {
			segment := models.TextOf(request.Messages[0])
			return testkit.ToolCalls(
				shownIn(t, "calls", segment, "stands for: "),
				shownIn(t, "whole", segment, "ref of its result.\n"),
				shownIn(t, "search", segment, "in full;\n"),
				// A model that calls the tool by its own name is understood too.
				callWith(t, "by-name", "read_segment", map[string]int{"segment": 1}),
			)
		},
		says("I read it"),
		says("fourth"),
		func(request models.ModelRequest) testkit.Script {
			merged := models.TextOf(request.Messages[0])
			return testkit.ToolCalls(
				shownIn(t, "merged-whole", merged, "Merged segments. "),
				shownIn(t, "merged-search", merged, "for each segment in "),
				shownIn(t, "merged-calls", merged, "searches them. "),
			)
		},
	)
	runner, st := newRunner(t, pickAgent(model))
	first, err := runner.Run(context.Background(), host.RunRequest{Prompt: "open the text"})
	if err != nil {
		t.Fatal(err)
	}
	id := first.SessionID
	runOn(t, runner, id, "again")
	mustCompactRun(t, runner, id, compaction.CompactConfig{})
	runOn(t, runner, id, "what did I open first?")
	runOn(t, runner, id, "once more")
	if result := mustCompactRun(t, runner, id, compaction.CompactConfig{SegmentBudgetTokens: 1}); result.Merge == nil || !result.Merge.Merged {
		t.Fatalf("compact = %+v, want a merge", result)
	}
	other, err := host.New(host.Config{Store: st, Profiles: registry(t, pickAgent(model)), DefaultAgent: "a"})
	if err != nil {
		t.Fatal(err)
	}
	here, _ := inspectJSON(t, runner, id)
	if there, _ := inspectJSON(t, other, id); there != here {
		t.Errorf("another Runner builds another request after the merge:\n%s\nwant\n%s", there, here)
	}
	runOn(t, other, id, "and before the merge?")

	requests := model.Requests()
	if len(requests) != 8 {
		t.Fatalf("the model was sent %d requests, want 8", len(requests))
	}
	checkDeclared(t, requests, "call", "pick", "export")
	whole := []string{"[user] open the text", "[call lookup]", "found", "[assistant] opened", "End of segment 1."}
	for _, c := range []struct {
		request int
		call    models.ToolCallID
		holds   []string
	}{
		{4, "calls", []string{"lookup", "[result:call-lookup]"}},
		{4, "whole", whole},
		{4, "search", []string{`Search for "text"`, "open the text"}},
		{4, "by-name", whole},
		{7, "merged-whole", whole},
		{7, "merged-search", []string{`Search for "text"`, "open the text"}},
		{7, "merged-calls", []string{"lookup", "[result:call-lookup]"}},
	} {
		got := answered(requests[c.request], c.call)
		for _, want := range c.holds {
			if !strings.Contains(got, want) {
				t.Errorf("%s lacks %q:\n%s", c.call, want, got)
			}
		}
	}
}

// The read tools behind call are found with pick, by name and by what they do,
// and are listed for the Session. The lowest Effect cap keeps them, and hides a
// Tool of the same place that is above it.
func TestTheReadToolsBehindCallAreFoundAndListedUnderACap(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	refund := testkit.NewFakeTool("refund", "refunded")
	model := testkit.NewFakeModel(testkit.ToolCalls(
		callWith(t, "named", models.PickToolName, map[string]string{"query": "read_result, read_segment"}),
		callWith(t, "described", models.PickToolName, map[string]string{"query": "original messages of a compacted segment"}),
		callWith(t, "above", models.CallToolName, map[string]any{"name": "refund", "parameters": struct{}{}}),
	), testkit.Text("done"))
	runner, _ := newRunner(t, profile.AgentProfile{Name: "a", Model: model, MaxEffect: models.ToolEffectRead, PickSources: []core.ToolSource{toolList{
		models.ToolWithEffect(testkit.NewFakeTool("lookup", "found"), models.ToolEffectRead),
		models.ToolWithEffect(refund, models.ToolEffectWriteExternal),
	}}})
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "a"})
	if err != nil {
		t.Fatal(err)
	}
	entries, err := runner.Tools(ctx, "a", s.ID)
	if err != nil {
		t.Fatal(err)
	}
	own, err := runner.Tools(ctx, "a", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"read_result", "read_segment"} {
		if entry, ok := entryOf(entries, tool); !ok || !entry.Active || entry.Spec.Effect != models.ToolEffectRead {
			t.Errorf("the Session lists %s as %+v, %v, want it active", tool, entry, ok)
		}
		if _, ok := entryOf(own, tool); ok {
			t.Errorf("the Agent's own surface lists %s", tool)
		}
	}
	if _, ok := entryOf(entries, "refund"); ok {
		t.Error("the Session lists refund, which is above its cap")
	}

	runOn(t, runner, s.ID, "go")
	last, _ := model.LastRequest()
	checkDeclared(t, model.Requests(), "call", "pick")
	definitions := strings.Split(answered(last, "named"), "\n")
	if len(definitions) != 2 || !strings.HasPrefix(definitions[0], `{"name":"read_result",`) || !strings.HasPrefix(definitions[1], `{"name":"read_segment",`) {
		t.Errorf("pick of both names = %q", definitions)
	}
	if got := answered(last, "described"); !strings.Contains(got, `{"name":"read_segment",`) {
		t.Errorf("pick of what read_segment does = %q", got)
	}
	if result := resultsOf(last)["above"].ToolResult; refund.Calls() != 0 || result == nil || result.Status == models.ToolResultStatusOK {
		t.Errorf("under a cap of read, refund ran %d times and answered %+v", refund.Calls(), result)
	}
}

// Nothing moves behind call for an Agent without PickSources, whatever else it
// has there, nor for one with a ReadBack of its own: the tools are declared, and
// a preview and a Segment name them directly.
func TestDeclaredReadToolsAreNamedDirectly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, c := range map[string]struct {
		edit     func(*profile.AgentProfile)
		declared []string
	}{
		"no PickSources": {
			func(p *profile.AgentProfile) {
				p.PickSources, p.ToolSets = nil, []profile.ToolSet{{Set: filesToolSet{}}}
			},
			[]string{"call", "pick", "export", "read_result", "read_segment"},
		},
		"its own ReadBack": {
			func(p *profile.AgentProfile) { p.ReadBack = readBackProbe{} },
			[]string{"call", "pick", "export", "probe_read_back"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			model := testkit.NewFakeModel(testkit.ToolCalls(callWith(t, "big-1", "export", struct{}{})), testkit.Text("exported"))
			agent := pickAgent(model)
			c.edit(&agent)
			runner, st := newRunner(t, agent)
			first, err := runner.Run(ctx, host.RunRequest{Prompt: "export the orders"})
			if err != nil {
				t.Fatal(err)
			}
			last, _ := model.LastRequest()
			if got := toolIDsOf(last); !slices.Equal(got, c.declared) {
				t.Errorf("the request declares %q, want %q", got, c.declared)
			}
			if got := answered(last, "big-1"); !strings.Contains(got, `Read it page by page with read_result(ref="result:big-1", page=1);`) {
				t.Errorf("the preview ends %q", got[max(0, len(got)-200):])
			}
			runOn(t, runner, first.SessionID, "again")
			mustCompactRun(t, runner, first.SessionID, compaction.CompactConfig{})
			segment := models.TextOf(viewOf(t, st, first.SessionID).Segments()[0].Messages[0])
			if !strings.Contains(segment, "read_segment(1) returns the segment in full; read_segment(find=\"text\") searches all segments.") || strings.Contains(segment, models.CallToolName+" {") {
				t.Errorf("the Segment names its tools so:\n%.700s", segment)
			}
		})
	}
}
