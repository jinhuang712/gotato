package core

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

func TestFailedToolSetResolutionDoesNotFailNewSession(t *testing.T) {
	t.Parallel()
	set := &stubToolSet{name: "files", err: errors.New("catalog is down")}
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("done")}}
	agent, err := NewSession(context.Background(), WithModel(model), WithToolSet(set))
	if err != nil {
		t.Fatalf("a ToolSet that does not resolve failed NewSession: %v", err)
	}
	_ = agent.Close(context.Background())
}

func TestDeferredToolSetsResolveDuringPrompt(t *testing.T) {
	t.Parallel()
	tool := &docTool{id: "read"}
	set := &stubToolSet{name: "files", tools: []models.Tool{tool}}
	model := &recordingModel{scripts: [][]models.ModelEvent{parallelCallScript("files.read"), finalScript("done")}}
	agent := newSearchSession(t, model, withDeferToolSets(), WithToolSet(set))
	if set.calls != 0 {
		t.Fatalf("NewSession resolved the ToolSet %d times, want 0", set.calls)
	}
	if _, err := agent.Prompt(t.Context(), models.UserMessage("read")); err != nil {
		t.Fatal(err)
	}
	if set.calls != 1 || tool.runs.Load() != 1 {
		t.Fatalf("Prompt resolved the ToolSet %d times and called the Tool %d times, want 1 each", set.calls, tool.runs.Load())
	}
}

type lazyDescribingSet struct {
	stubToolSet

	describe func() string
}

// Spec describes the ToolSet once Tools has been called.
func (s *lazyDescribingSet) Spec() models.ToolSetSpec {
	spec := s.stubToolSet.Spec()
	if s.calls > 0 {
		spec.Description = s.describe()
	}
	return spec
}

// TestLazyToolSetDescriptionStaysStable checks the catalog sent on each Run.
func TestLazyToolSetDescriptionStaysStable(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		options []SessionOption
	}{
		{name: "immediate"},
		{name: "deferred", options: []SessionOption{withDeferToolSets()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const firstDescription = "Read files from a workspace"
			set := &lazyDescribingSet{
				name:     "files",
				tools:    []models.Tool{&docTool{id: "read"}},
				describe: func() string { return firstDescription },
			}
			model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("first"), finalScript("second")}}
			agent := newSearchSession(t, model, append(tc.options, WithToolSet(set))...)
			play(t, agent, "first")
			first := catalogOf(model, 0)
			if !strings.Contains(first, "files — "+firstDescription+"\n") {
				t.Errorf("first Run's catalog = %q, want the description %q", first, firstDescription)
			}

			set.describe = func() string { return "A new description after reconnect" }
			play(t, agent, "second")
			if got := catalogOf(model, 1); got != first {
				t.Errorf("second Run's catalog = %q, want %q", got, first)
			}
			if got := agent.ToolSets()[0].Description; got != firstDescription {
				t.Errorf("ToolSets description = %q, want %q", got, firstDescription)
			}
		})
	}
}

// TestToolSetDescriptionPanicFailsResolution checks the deferred Spec read.
func TestToolSetDescriptionPanicFailsResolution(t *testing.T) {
	t.Parallel()
	set := &lazyDescribingSet{
		name:     "files",
		tools:    []models.Tool{&docTool{id: "read"}},
		describe: func() string { panic("broken Spec after connecting") },
	}
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("done")}}
	agent := newSearchSession(t, model, withDeferToolSets(), WithToolSet(set))
	play(t, agent, "first")
	status := agent.ToolSets()[0]
	if !status.Unavailable || len(status.Tools) != 0 {
		t.Errorf("ToolSet status = %+v, want unavailable with no Tools", status)
	}
}

func TestDeferredToolSetsStillValidateSessionConstruction(t *testing.T) {
	t.Parallel()
	set := &stubToolSet{name: "files"}
	conflict := aliasTool{id: "files.read"}
	source := &dynamicSource{}
	source.set(conflict)
	for name, option := range map[string]SessionOption{
		"duplicate ToolSet": WithToolSet(set),
		"root Tool":         WithTools(conflict),
		"ToolSource":        WithToolSource(source),
	} {
		t.Run(name, func(t *testing.T) {
			agent, err := NewSession(t.Context(), WithModel(&recordingModel{}), withDeferToolSets(), WithToolSet(set), option)
			if err == nil {
				_ = agent.Close(t.Context())
			}
			if !models.IsCode(err, models.CodeInvalidArgument) {
				t.Fatalf("NewSession error = %v, want invalid_argument", err)
			}
		})
	}
	if set.calls != 0 {
		t.Fatalf("NewSession resolved the ToolSet %d times, want 0", set.calls)
	}
}

func TestToolSetConstructionValidation(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("x")}}
	_, err := NewSession(context.Background(), WithModel(model),
		WithActiveToolSet(&stubToolSet{name: "files", tools: []models.Tool{&namedTool{id: "read"}}}),
		WithActiveToolSet(&stubToolSet{name: "files", tools: []models.Tool{&namedTool{id: "write"}}}),
	)
	if !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("duplicate ToolSet name = %v", err)
	}
	_, err = NewSession(context.Background(), WithModel(model),
		WithActiveToolSet(&stubToolSet{name: "files.deep", tools: []models.Tool{&namedTool{id: "read"}}}),
	)
	if !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("dotted ToolSet name = %v", err)
	}
	// A ToolSet that returns a duplicate local Tool name is unavailable.
	dup := &stubToolSet{name: "files", tools: []models.Tool{&namedTool{id: "read"}, &namedTool{id: "read"}}}
	if agent, err := NewSession(context.Background(), WithModel(model), WithActiveToolSet(dup)); err != nil {
		t.Fatalf("duplicate local Tool name = %v", err)
	} else {
		if agent.tools.registry.sets[0].failure == nil {
			t.Fatal("a ToolSet with a duplicate local Tool name is not marked unavailable")
		}
		_ = agent.Close(context.Background())
	}
	if _, err := NewSession(context.Background(), WithModel(model), WithToolSet(nil)); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("nil ToolSet = %v", err)
	}
}

type panicSpecToolSet struct{}

func (panicSpecToolSet) Spec() models.ToolSetSpec { panic("broken Spec") }

func (panicSpecToolSet) Tools(context.Context) ([]models.Tool, error) { return nil, nil }

func TestToolSetSpecPanicBecomesRuntimeError(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("x")}}
	_, err := NewSession(context.Background(), WithModel(model), WithActiveToolSet(panicSpecToolSet{}))
	if err == nil {
		t.Fatal("a panicking ToolSet.Spec did not fail NewSession")
	}
	if !models.IsCode(err, models.CodeExtensionFailure) {
		t.Fatalf("ToolSet.Spec panic = %v, want extension_failure", err)
	}
}

// panicSpecTool is a Tool whose Spec panics.
type panicSpecTool struct{}

func (panicSpecTool) Spec() models.ToolSpec { panic("broken Tool Spec") }

func (panicSpecTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	return models.ToolResult{}, nil
}

// A ToolSet that returns a bad Tool, a typed nil or one whose Spec panics, is
// unavailable as a whole; the process and the Session go on.
func TestABadToolMakesItsToolSetUnavailable(t *testing.T) {
	t.Parallel()
	for name, bad := range map[string]models.Tool{"typed nil": (*docTool)(nil), "Spec panics": panicSpecTool{}} {
		t.Run(name, func(t *testing.T) {
			set := &stubToolSet{name: "files", tools: []models.Tool{&docTool{id: "read"}, bad}}
			model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("done")}}
			agent, err := NewSession(context.Background(), WithModel(model), WithToolSet(set), WithTools(&docTool{id: "root"}))
			if err != nil {
				t.Fatalf("NewSession: %v", err)
			}
			defer func() { _ = agent.Close(context.Background()) }()
			if got := unavailableStages(runEvents(t, agent, "go")); !slices.Equal(got, []string{"toolset:files"}) {
				t.Fatalf("warnings = %v, want toolset:files", got)
			}
			if status := agent.ToolSets(); len(status) != 1 || !status[0].Unavailable || len(status[0].Tools) != 0 {
				t.Fatalf("ToolSets = %+v, want files unavailable with no Tools", status)
			}
		})
	}
}

// specCountingTool counts how often its Spec is read.
type specCountingTool struct {
	id    string
	reads atomic.Int32
}

func (t *specCountingTool) Spec() models.ToolSpec {
	t.reads.Add(1)
	return models.ToolSpec{ID: t.id, Effect: models.ToolEffectRead}
}

func (t *specCountingTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	return models.ToolResult{}, nil
}

// A Tool's Spec is read once, when the Tool is resolved: a root Tool at
// NewSession, a ToolSet's Tool at each resolution.
func TestToolSpecIsReadWhenTheToolIsResolved(t *testing.T) {
	t.Parallel()
	root := &specCountingTool{id: "root"}
	listed := &specCountingTool{id: "read"}
	set := &stubToolSet{name: "files", tools: []models.Tool{listed}}
	model := &recordingModel{scripts: [][]models.ModelEvent{
		callTool("c1", "root"), finalScript("one"),
		pickFor("c2", "files.read"), finalScript("two"),
	}}
	agent, err := NewSession(context.Background(), WithModel(model), WithTools(root), WithToolSet(set))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	for _, text := range []string{"one", "two"} {
		if _, err := agent.Prompt(context.Background(), models.UserMessage(text)); err != nil {
			t.Fatal(err)
		}
	}
	if got := root.reads.Load(); got != 1 {
		t.Fatalf("root Spec read %d times, want once", got)
	}
	// NewSession resolves the ToolSet for the first Run, the second Run
	// resolves it again.
	if got := listed.reads.Load(); got != 2 {
		t.Fatalf("ToolSet Tool Spec read %d times, want 2", got)
	}
}

// A root Tool whose Spec panics fails NewSession with a code, not the process.
func TestARootToolWhoseSpecPanicsFailsNewSession(t *testing.T) {
	t.Parallel()
	_, err := NewSession(context.Background(), WithModel(&testModel{}), WithTools(panicSpecTool{}))
	if !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("err = %v, want invalid_argument", err)
	}
}

func specIDs(specs []models.ToolSpec) []string {
	ids := make([]string, 0, len(specs))
	for _, spec := range specs {
		ids = append(ids, spec.ID)
	}
	return ids
}
