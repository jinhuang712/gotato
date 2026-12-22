package core

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// flakySet is a ToolSet whose answer the test changes between Runs.
type flakySet struct {
	name  string
	mu    sync.Mutex
	tools []models.Tool
	err   error
}

func (s *flakySet) Spec() models.ToolSetSpec {
	return models.ToolSetSpec{Name: s.name, Description: s.name + " tools"}
}

func (s *flakySet) Tools(context.Context) ([]models.Tool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	return slices.Clone(s.tools), nil
}

func (s *flakySet) set(tools []models.Tool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tools, s.err = tools, err
}

func runEvents(t *testing.T, agent *Session, text string) []Event {
	t.Helper()
	sub, err := agent.Subscribe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	if _, err := agent.Prompt(context.Background(), models.UserMessage(text)); err != nil {
		t.Fatal(err)
	}
	var events []Event
	for {
		event, err := sub.Next(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, event)
		if event.Kind() == EventKindRunEnded {
			return events
		}
	}
}

func unavailableStages(events []Event) []string {
	var stages []string
	for _, event := range events {
		if e, ok := event.(ExtensionFailed); ok && strings.HasPrefix(e.Stage, "toolset:") {
			stages = append(stages, e.Stage)
		}
	}
	return stages
}

func TestAToolSetThatFailsIsSkippedAndTheOthersWork(t *testing.T) {
	t.Parallel()
	orders, _ := ordersSet()
	down := &flakySet{name: "mail", err: errors.New("mail server is down")}
	model := &recordingModel{scripts: [][]models.ModelEvent{
		pickFor("s1", "orders.lookup"),
		through("c1", `{"name":"orders.lookup","parameters":{}}`),
		finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithToolSet(orders), WithToolSet(down))
	events := runEvents(t, agent, "go")
	if got := unavailableStages(events); !slices.Equal(got, []string{"toolset:mail"}) {
		t.Fatalf("warnings = %v", got)
	}
	description := descriptionOf(model, 0, models.PickToolName)
	if !strings.Contains(description, "mail — mail tools (unavailable now; no tools)") {
		t.Fatalf("the catalog does not say mail is unavailable:\n%s", description)
	}
	if !strings.Contains(description, "orders.lookup") {
		t.Fatalf("the other ToolSet is missing:\n%s", description)
	}
	if text := textOfResult(resultOf(t, model, 2, "c1")); text != "ran lookup" {
		t.Fatalf("the working ToolSet did not run: %q", text)
	}
}

func TestAToolAddedOrRemovedBetweenRunsIsSeenAtTheNextRun(t *testing.T) {
	t.Parallel()
	set := &flakySet{name: "files", tools: []models.Tool{&docTool{id: "read", description: "read a file"}}}
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("a"), finalScript("b"), finalScript("c")}}
	agent := newSearchSession(t, model, WithToolSet(set))
	runEvents(t, agent, "one")
	set.set([]models.Tool{&docTool{id: "read", description: "read a file"}, &docTool{id: "write", description: "write a file"}}, nil)
	runEvents(t, agent, "two")
	set.set([]models.Tool{&docTool{id: "write", description: "write a file"}}, nil)
	runEvents(t, agent, "three")
	first, second, third := descriptionOf(model, 0, models.PickToolName), descriptionOf(model, 1, models.PickToolName), descriptionOf(model, 2, models.PickToolName)
	if !strings.Contains(first, "files.read") || strings.Contains(first, "files.write") {
		t.Fatalf("first catalog:\n%s", first)
	}
	if !strings.Contains(second, "files.read, files.write") {
		t.Fatalf("a tool added between Runs is not in the next catalog:\n%s", second)
	}
	if strings.Contains(third, "files.read") || !strings.Contains(third, "files.write") {
		t.Fatalf("a tool removed between Runs is still in the catalog:\n%s", third)
	}
}

func TestAnUnchangedCatalogIsByteForByteTheSame(t *testing.T) {
	t.Parallel()
	set, _ := ordersSet()
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("a"), finalScript("b"), finalScript("c")}}
	agent := newSearchSession(t, model, WithToolSet(set))
	for _, text := range []string{"one", "two", "three"} {
		runEvents(t, agent, text)
	}
	want := descriptionOf(model, 0, models.PickToolName)
	if want == "" {
		t.Fatal("no catalog")
	}
	for i := 1; i < 3; i++ {
		if got := descriptionOf(model, i, models.PickToolName); got != want {
			t.Fatalf("Run %d changed the catalog:\n%s\n---\n%s", i, want, got)
		}
	}
}

func TestARecoveredToolSetComesBack(t *testing.T) {
	t.Parallel()
	read := &docTool{id: "read", description: "read a file"}
	set := &flakySet{name: "files", tools: []models.Tool{read}}
	model := &recordingModel{scripts: [][]models.ModelEvent{
		finalScript("one"),
		through("down", `{"name":"files.read","parameters":{}}`), finalScript("two"),
		through("up", `{"name":"files.read","parameters":{}}`), finalScript("three"),
	}}
	other := &describedSet{name: "mail", tools: []models.Tool{&docTool{id: "send", description: "send mail"}}}
	agent := newSearchSession(t, model, WithToolSet(set), WithToolSet(other))
	runEvents(t, agent, "one")
	set.set(nil, errors.New("down"))
	down := runEvents(t, agent, "two")
	if got := unavailableStages(down); !slices.Equal(got, []string{"toolset:files"}) {
		t.Fatalf("warnings = %v", got)
	}
	if result := resultOf(t, model, 2, "down"); result.Executed || read.runs.Load() != 0 {
		t.Fatalf("an unavailable ToolSet's tool ran: %+v", result)
	}
	set.set([]models.Tool{read}, nil)
	up := runEvents(t, agent, "three")
	if got := unavailableStages(up); len(got) != 0 {
		t.Fatalf("warnings after recovery = %v", got)
	}
	if result := resultOf(t, model, 4, "up"); result.Status != models.ToolResultStatusOK || read.runs.Load() != 1 {
		t.Fatalf("the recovered ToolSet's tool did not run: %+v", result)
	}
}

func TestToolSetsAreNotResolvedTwiceBeforeTheFirstRun(t *testing.T) {
	t.Parallel()
	set := &stubToolSet{name: "files", tools: []models.Tool{&namedTool{id: "read"}}}
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("a"), finalScript("b")}}
	agent := newSearchSession(t, model, WithToolSet(set))
	runEvents(t, agent, "one")
	if set.calls != 1 {
		t.Fatalf("resolutions before the first Run's request = %d, want 1", set.calls)
	}
	runEvents(t, agent, "two")
	if set.calls != 2 {
		t.Fatalf("resolutions after the second Run = %d, want 2", set.calls)
	}
}
