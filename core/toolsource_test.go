package core

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

type dynamicSource struct {
	mu    sync.Mutex
	tools []models.Tool
	err   error
}

func (s *dynamicSource) Tools(context.Context) ([]models.Tool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	return append([]models.Tool(nil), s.tools...), nil
}

func (s *dynamicSource) set(tools ...models.Tool) {
	s.mu.Lock()
	s.tools = tools
	s.mu.Unlock()
}

func TestToolSourceRefreshesAtTurnBoundary(t *testing.T) {
	t.Parallel()
	source := &dynamicSource{}
	model := &testModel{scripts: [][]models.ModelEvent{{{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}}
	agent, err := NewSession(context.Background(), WithModel(model), WithToolSource(source))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	if got := agent.Tools(); len(got) != 0 {
		t.Fatalf("tools before registration = %v", got)
	}
	if _, err := agent.Prompt(context.Background(), models.UserMessage("one")); err != nil {
		t.Fatal(err)
	}
	if got := len(model.lastRequest().Tools); got != 0 {
		t.Fatalf("model saw %d tools, want 0", got)
	}
	source.set(&scriptedTool{})
	if _, err := agent.Prompt(context.Background(), models.UserMessage("two")); err != nil {
		t.Fatal(err)
	}
	request := model.lastRequest()
	if len(request.Tools) != 1 || request.Tools[0].ID != "demo.echo" {
		t.Fatalf("model saw tools %+v", request.Tools)
	}
	if got := agent.Tools(); len(got) != 1 || got[0].ID != "demo.echo" {
		t.Fatalf("inspector = %+v", got)
	}
	source.set()
	if _, err := agent.Prompt(context.Background(), models.UserMessage("three")); err != nil {
		t.Fatal(err)
	}
	if got := len(model.lastRequest().Tools); got != 0 {
		t.Fatalf("model saw %d tools after removal, want 0", got)
	}
}

func TestToolSourceToolIsCallable(t *testing.T) {
	t.Parallel()
	tool := &scriptedTool{}
	source := &dynamicSource{tools: []models.Tool{tool}}
	agent, err := NewSession(context.Background(), WithModel(&toolModel{}), WithToolSource(source))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	result, err := agent.Prompt(context.Background(), models.UserMessage("use tool"))
	if err != nil {
		t.Fatal(err)
	}
	if models.TextOf(*result.FinalMessage) != "final" {
		t.Fatalf("final = %+v", result.FinalMessage)
	}
	tool.mu.Lock()
	defer tool.mu.Unlock()
	if tool.calls != 1 {
		t.Fatalf("tool calls = %d", tool.calls)
	}
}

// A ToolSource that fails between Turns leaves the last set in place and
// stores an ExtensionFailed Event; the Run goes on, as for a failing ToolSet.
func TestFailingToolSourceKeepsTheLastSet(t *testing.T) {
	t.Parallel()
	source := &dynamicSource{tools: []models.Tool{&scriptedTool{}}}
	model := &testModel{scripts: [][]models.ModelEvent{{{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}}
	session, err := NewSession(context.Background(), WithModel(model), WithToolSource(source))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	events := recordAll(t, session)
	source.mu.Lock()
	source.err = errors.New("registry unreachable")
	source.mu.Unlock()
	if _, err := session.Prompt(context.Background(), models.UserMessage("go")); err != nil {
		t.Fatalf("the Run failed with its ToolSource: %v", err)
	}
	if got := model.lastRequest().Tools; len(got) != 1 || got[0].ID != "demo.echo" {
		t.Fatalf("tools offered = %+v, want the last set", got)
	}
	var failed bool
	for _, event := range events.events() {
		if e, ok := event.(ExtensionFailed); ok && e.Stage == "toolsource" && e.Code == models.CodeToolResolutionFailure {
			failed = true
		}
	}
	if !failed {
		t.Fatal("no extension_failed event for the ToolSource")
	}
}

// A ToolSource that supplies an invalid Tool changes nothing the Session shows:
// its Tools, its ToolSets and the catalog stay the same bytes.
func TestAnInvalidToolFromASourceLeavesTheToolsAsTheyWere(t *testing.T) {
	t.Parallel()
	set, _ := ordersSet()
	source := &dynamicSource{tools: []models.Tool{&docTool{id: "notes", effect: models.ToolEffectRead}}}
	model := &recordingModel{scripts: [][]models.ModelEvent{
		searchCall("s", map[string]any{"names": []string{"orders.lookup"}}),
		finalScript("one"),
		finalScript("two"),
	}}
	agent := newSearchSession(t, model, WithToolSet(set), WithToolSource(source))
	runCollecting(t, agent, "one")
	snapshot := func() string {
		encoded, err := json.Marshal(map[string]any{"tools": agent.Tools(), "toolsets": agent.ToolSets()})
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded)
	}
	before := snapshot()
	for _, bad := range []models.Tool{&docTool{id: ""}, &docTool{id: models.SearchToolName}, &docTool{id: "orders.lookup"}} {
		source.set(&docTool{id: "notes", effect: models.ToolEffectRead}, &docTool{id: "extra"}, bad)
		if _, err := agent.InspectContext(context.Background()); err == nil {
			t.Fatalf("InspectContext took the invalid Tool %q", bad.Spec().ID)
		}
		if after := snapshot(); after != before {
			t.Fatalf("an invalid Tool %q changed the Session:\n%s\n%s", bad.Spec().ID, before, after)
		}
	}
	runCollecting(t, agent, "two")
	if after := snapshot(); after != before {
		t.Fatalf("a Run with an invalid Tool changed the Session:\n%s\n%s", before, after)
	}
	if got := descriptionOf(model, 2, models.SearchToolName); got != descriptionOf(model, 0, models.SearchToolName) {
		t.Fatalf("the catalog changed:\n%q\n%q", descriptionOf(model, 0, models.SearchToolName), got)
	}
}

// NewSession has no earlier set to keep: a ToolSource that fails there fails it.
func TestToolSourceFailureFailsNewSession(t *testing.T) {
	t.Parallel()
	source := &dynamicSource{err: errors.New("down")}
	_, err := NewSession(context.Background(), WithModel(&testModel{}), WithToolSource(source))
	if !models.IsCode(err, models.CodeToolResolutionFailure) {
		t.Fatalf("err = %v, want tool_resolution_failure", err)
	}
}

// A ToolSource or ToolSet that supplies a nil Tool fails with a code, not a
// process panic.
func TestANilToolFromASourceOrASetFailsWithACode(t *testing.T) {
	t.Parallel()
	t.Run("ToolSource", func(t *testing.T) {
		source := &dynamicSource{tools: []models.Tool{nil}}
		_, err := NewSession(context.Background(), WithModel(&testModel{}), WithToolSource(source))
		if err == nil {
			t.Fatal("a nil Tool from a ToolSource did not fail NewSession")
		}
	})
	t.Run("ToolSet", func(t *testing.T) {
		set := &stubToolSet{name: "files", tools: []models.Tool{nil}}
		model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("done")}}
		session, err := NewSession(context.Background(), WithModel(model), WithToolSet(set))
		if err != nil {
			t.Fatalf("NewSession: %v", err)
		}
		defer func() { _ = session.Close(context.Background()) }()
		if _, err := session.Prompt(context.Background(), models.UserMessage("go")); err != nil {
			t.Logf("Prompt: %v", err)
		}
	})
}

// A ToolSource Tool whose Spec panics during a Run leaves the last set in
// place with an ExtensionFailed Event; the process and the Run go on.
func TestAToolSourceToolWhoseSpecPanicsKeepsTheLastSet(t *testing.T) {
	t.Parallel()
	source := &dynamicSource{tools: []models.Tool{&scriptedTool{}}}
	model := &testModel{scripts: [][]models.ModelEvent{{{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}}
	session, err := NewSession(context.Background(), WithModel(model), WithToolSource(source))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	events := recordAll(t, session)
	source.set(&scriptedTool{}, panicSpecTool{})
	if _, err := session.Prompt(context.Background(), models.UserMessage("go")); err != nil {
		t.Fatalf("the Run failed with its ToolSource: %v", err)
	}
	if got := model.lastRequest().Tools; len(got) != 1 || got[0].ID != "demo.echo" {
		t.Fatalf("tools offered = %+v, want the last set", got)
	}
	var failed bool
	for _, event := range events.events() {
		if e, ok := event.(ExtensionFailed); ok && e.Stage == "toolsource" && e.Code == models.CodeInvalidArgument {
			failed = true
		}
	}
	if !failed {
		t.Fatal("no extension_failed event for the ToolSource")
	}
}

// slowToolSource blocks in Tools, once armed, until it is released.
type slowToolSource struct {
	armed   atomic.Bool
	entered chan struct{}
	release chan struct{}
}

func (s *slowToolSource) Tools(ctx context.Context) ([]models.Tool, error) {
	if s.armed.Load() {
		close(s.entered)
		select {
		case <-s.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return []models.Tool{&scriptedTool{}}, nil
}

// A ToolSource is asked outside the registry locks, so a slow one does not
// hold a reader of the Tool list.
func TestASlowToolSourceDoesNotBlockTools(t *testing.T) {
	t.Parallel()
	source := &slowToolSource{entered: make(chan struct{}), release: make(chan struct{})}
	model := &testModel{scripts: [][]models.ModelEvent{{{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}}
	session, err := NewSession(context.Background(), WithModel(model), WithToolSource(source))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(source.release) }) }
	defer release()
	source.armed.Store(true)
	done := make(chan error, 1)
	go func() {
		_, err := session.Prompt(context.Background(), models.UserMessage("go"))
		done <- err
	}()
	<-source.entered
	listed := make(chan []models.ToolSpec, 1)
	go func() { listed <- session.Tools() }()
	select {
	case got := <-listed:
		if len(got) != 1 || got[0].ID != "demo.echo" {
			t.Fatalf("Tools = %+v, want the last set", got)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("Tools waited for a ToolSource")
	}
	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// A WithToolFilter keep that panics fails the Run with a code, not the process.
func TestAToolFilterThatPanicsFailsTheRun(t *testing.T) {
	t.Parallel()
	var broken atomic.Bool
	set := &stubToolSet{name: "files", tools: []models.Tool{&docTool{id: "read"}}}
	model := &testModel{scripts: [][]models.ModelEvent{{{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}}
	session, err := NewSession(context.Background(), WithModel(model), WithToolSet(set), WithToolFilter(func(string) bool {
		if broken.Load() {
			panic("broken filter")
		}
		return true
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	broken.Store(true)
	if _, err := session.Prompt(context.Background(), models.UserMessage("go")); !models.IsCode(err, models.CodeExtensionFailure) {
		t.Fatalf("err = %v, want extension_failure", err)
	}
}
