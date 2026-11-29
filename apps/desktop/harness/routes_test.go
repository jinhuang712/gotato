package harness

import (
	"context"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/testkit"
)

// Status, Catalog and the task routes answer from the Config.
func TestStatusCatalogAndTasks(t *testing.T) {
	tasks := &fakeTasks{}
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), func(cfg *Config) {
		cfg.Tasks = tasks
		cfg.Socket = "/run/x.sock"
		cfg.Describe = func(workspace string) ([]contract.RuleInfo, []contract.SkillInfo, []string) {
			return []contract.RuleInfo{{Layer: "workspace", Path: workspace + "/AGENTS.md"}}, nil, nil
		}
	})
	var status contract.Status
	if code := r.do(http.MethodGet, contract.RouteStatus, nil, &status); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if status.PID != os.Getpid() || status.Version != "test" || status.Socket != "/run/x.sock" || status.Draining {
		t.Errorf("status = %+v", status)
	}
	var catalog contract.Catalog
	r.do(http.MethodGet, contract.RouteCatalog+"?workspace=/w", nil, &catalog)
	if !catalog.KeySet || len(catalog.Models) != len(DefaultModels) || !slices.Equal(catalog.Efforts, Efforts) ||
		catalog.Workspace != "/w" || len(catalog.Rules) != 1 || catalog.DefaultModel == "" {
		t.Errorf("catalog = %+v", catalog)
	}
	var list contract.TaskList
	if code := r.do(http.MethodGet, contract.RouteTasks, nil, &list); code != http.StatusOK || list.Tasks == nil {
		t.Errorf("tasks = %d %+v", code, list)
	}
	if code := r.do(http.MethodPost, path(contract.RouteStopTask, "t1"), nil, nil); code != http.StatusNotFound {
		t.Errorf("stop of an unknown task = %d, want 404", code)
	}
}

// RouteShutdown answers 202 and closes Shutdown.
func TestShutdownRoute(t *testing.T) {
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), nil)
	select {
	case <-r.h.Shutdown():
		t.Fatal("Shutdown is closed before the request")
	default:
	}
	if code := r.do(http.MethodPost, contract.RouteShutdown, nil, nil); code != http.StatusAccepted {
		t.Errorf("shutdown = %d, want 202", code)
	}
	<-r.h.Shutdown()
}

// RouteEvents sends tasks when the count of running tasks changes.
func TestEventsNoticeTasks(t *testing.T) {
	tasks := &fakeTasks{}
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), func(cfg *Config) { cfg.Tasks = tasks })
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, r.server.URL+contract.RouteEvents, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := r.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	kinds := make(chan string, 64)
	go readNotices(response, kinds)
	tasks.set(1)
	expect(t, kinds, contract.NoticeTasks, "on a task start")
}

// Drain refuses new Prompts and ends the event streams.
func TestDrainRefusesPrompts(t *testing.T) {
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), nil)
	s := r.create(t.TempDir())
	if err := r.h.Drain(context.Background()); err != nil {
		t.Fatalf("Drain: %v", err)
	}
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusServiceUnavailable {
		t.Errorf("prompt while draining = %d %s, want 503", status, code)
	}
}

// A tool result past a page spills into the Record.
func TestLargeResultsSpill(t *testing.T) {
	call := gotato.ToolCall{ID: "c1", ToolID: "big", Arguments: []byte(`{}`)}
	model := testkit.NewFakeModel(testkit.ToolCalls(call), testkit.Text("done"))
	r := newRig(t, model, func(cfg *Config) {
		cfg.Tools = []gotato.Tool{testkit.NewFakeTool("big", strings.Repeat("x", 100_000))}
	})
	s := r.create(t.TempDir())
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	eventually(t, "the run", func() bool { return r.runsEnded(s.ID, gotato.RunStatusCompleted) == 1 })
	events, err := r.h.Runner().Events(t.Context(), s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(events, func(e gotato.Event) bool { _, ok := e.(gotato.ToolResultSpilled); return ok }) {
		t.Error("no tool_result_spilled in the Record")
	}
}
